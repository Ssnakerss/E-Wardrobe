package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// maxMutationsPerPush is the maximum number of mutations in a single push request.
const maxMutationsPerPush = 100

// minMutationBaseVersion is the base_version a non-create mutation has to anchor on.
// Entity versions start at 1, so 0 is only meaningful for a create, which anchors on
// nothing.
const minMutationBaseVersion = 1

// processPush validates and processes a batch of mutations.
// Each mutation is processed in its own transaction for independence.
func (s *Service) processPush(ctx context.Context, userID uuid.UUID, req PushRequest) (*PushResponse, error) {
	if len(req.Mutations) == 0 {
		return &PushResponse{Results: []MutationResult{}}, nil
	}

	if len(req.Mutations) > maxMutationsPerPush {
		return nil, fmt.Errorf("too many mutations: max %d, got %d", maxMutationsPerPush, len(req.Mutations))
	}

	results := make([]MutationResult, 0, len(req.Mutations))

	for _, mutation := range req.Mutations {
		result := s.processOneMutation(ctx, userID, mutation)
		results = append(results, result)
	}

	return &PushResponse{Results: results}, nil
}

// processOneMutation processes a single mutation in its own transaction.
func (s *Service) processOneMutation(ctx context.Context, userID uuid.UUID, mutation Mutation) MutationResult {
	result := MutationResult{
		MutationID: mutation.MutationID,
		Entity:     mutation.Entity,
		EntityID:   mutation.EntityID,
	}

	// Validate basic fields
	if !ValidEntityType(mutation.Entity) {
		result.Status = StatusValidationError
		result.Error = "unsupported entity type: " + mutation.Entity
		return result
	}

	if !ValidOperation(mutation.Operation) {
		result.Status = StatusValidationError
		result.Error = "unsupported operation: " + mutation.Operation
		return result
	}

	// Compute canonical hash
	requestHash := CanonicalHash(mutation.Payload)

	// Each mutation in its own transaction
	err := database.WithTransaction(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		// Wrap pgx.Tx for sqlc queries
		exec := &execAdapter{tx}
		q := sqlc.NewFromExecutor(exec)

		// 1. Lock user_sync_state FOR UPDATE.
		//
		// The lock serialises seq allocation for this user, so two concurrent pushes
		// cannot hand out the same seq. A user who has never pushed before has no row
		// to lock, and the lock query alone used to fail exactly there: the first push
		// of a new account was rejected. EnsureUserSyncState inserts the row first, in
		// this same transaction, and it is a no-op once the row exists.
		if err := q.EnsureUserSyncState(ctx, userID); err != nil {
			return fmt.Errorf("create sync state: %w", err)
		}

		if _, err := q.GetOrCreateUserSyncState(ctx, userID); err != nil {
			return fmt.Errorf("lock sync state: %w", err)
		}

		// 2. Check processed_mutations
		existing, err := q.GetProcessedMutation(ctx, sqlc.GetProcessedMutationParams{
			UserID:     userID,
			MutationID: mutation.MutationID,
		})
		if err != nil && err != sqlc.ErrNotFound {
			return fmt.Errorf("check processed: %w", err)
		}

		if existing.MutationID != uuid.Nil {
			// Already processed — compare hash
			if existing.RequestHash == requestHash {
				// Same mutation — return stored result
				result.Status = StatusDuplicate
				if status, ok := existing.Result["status"].(string); ok {
					result.Status = MutationStatus(status)
				}
				if ver, ok := existing.Result["entity_version"].(float64); ok {
					result.EntityVersion = int64(ver)
				}
				return nil
			}

			// Same mutation_id, different payload — reused ID
			result.Status = StatusMutationIDReused
			result.Error = "mutation_id reused with different payload"
			return nil
		}

		// 3. Check base_version.
		//
		// A create anchors on nothing, so it has to send 0. Every other operation
		// guards on the version the client last read, and 0 there would guard on a
		// version no row ever had: the update would fail against the database anyway,
		// so the request is rejected before anything is written.
		if mutation.Operation == "create" {
			if mutation.BaseVersion != 0 {
				result.Status = StatusValidationError
				result.Error = "create mutation must have base_version=0"
				return nil
			}
		} else if mutation.BaseVersion < minMutationBaseVersion {
			result.Status = StatusValidationError
			result.Error = fmt.Sprintf("%s mutation must have base_version >= %d", mutation.Operation, minMutationBaseVersion)
			return nil
		}

		// 4. Build the record the domain applier reads its input from.
		//
		// EntityVersion here is only a fallback: changejournal.BaseVersion prefers the
		// base_version carried in the payload, and the version the entity ends on is
		// reported by the applier rather than predicted from this value. The applier
		// still takes a changejournal.Change because that is the shape the domain
		// reads today; a sync-level DTO belongs to the pull/snapshot pass.
		change := changejournal.Change{
			UserID:        userID,
			Entity:        mutation.Entity,
			EntityID:      mutation.EntityID,
			Operation:     toSyncOperation(mutation.Operation),
			EntityVersion: mutation.BaseVersion + 1,
			Payload:       mutation.Payload,
		}

		// 5. Dispatch to the domain applier (wraps pgx.Tx as database.Tx).
		//
		// The applier goes through the same service path as a REST request, and the
		// service writes the sync_changes record inside this transaction. That is the
		// whole point of the single write path: the entity change and its journal
		// record either both commit or both roll back, and there is exactly one seq
		// per change. Writing a second record here, as an earlier version of this file
		// did, duplicated every mutation in the journal and burned a seq per copy.
		newVersion, err := s.dispatch(ctx, tx, userID, change, mutation.Operation)
		if err != nil {
			result.Status = s.mapDomainError(err)
			result.Error = err.Error()
			// On conflict, fetch the current entity state so the client can resolve it.
			if result.Status == StatusConflict {
				s.fetchConflictSnapshot(ctx, userID, mutation.Entity, mutation.EntityID.String(), &result)
			}
			return nil // not a transaction error
		}

		// 6. Save the processed mutation together with the result a replay returns
		// verbatim, so a retry sees the same version instead of a second one.
		result.Status = StatusApplied
		result.EntityVersion = newVersion

		resultPayload := map[string]any{
			"status":         string(result.Status),
			"entity_version": result.EntityVersion,
		}

		err = q.CreateProcessedMutation(ctx, sqlc.CreateProcessedMutationParams{
			UserID:      userID,
			MutationID:  mutation.MutationID,
			RequestHash: requestHash,
			Entity:      mutation.Entity,
			EntityID:    mutation.EntityID,
			Result:      resultPayload,
		})
		if err != nil {
			return fmt.Errorf("save processed mutation: %w", err)
		}

		return nil
	})

	if err != nil {
		// Transaction error (not a domain error)
		if result.Status == "" {
			result.Status = StatusValidationError
		}
		if result.Error == "" {
			result.Error = err.Error()
		}
	}

	return result
}

// toSyncOperation converts a client operation to a sync journal operation.
//
// The value lands in the change record the domain applier reads its input from. It is
// not the operation the journal ends up storing: since the single write path was
// introduced, the domain service writes the record itself and states the operation, so
// what the pull side sees for an archive is the upsert the items service wrote, not
// this mapping. The mapping is kept because the change record still carries the field;
// dropping it belongs with the sync-level DTO planned for the pull/snapshot pass.
func toSyncOperation(op string) string {
	switch op {
	case "create", "update":
		return "upsert"
	case "delete", "archive", "unarchive":
		return "delete"
	default:
		return "upsert"
	}
}

// fetchConflictSnapshot retrieves the current entity snapshot when a conflict occurs.
// The result is stored in result.Current so the client receives the authoritative state.
func (s *Service) fetchConflictSnapshot(ctx context.Context, userID uuid.UUID, entity, entityIDStr string, result *MutationResult) {
	if s.snapshotter == nil {
		return
	}
	entityID, err := uuid.Parse(entityIDStr)
	if err != nil {
		return
	}
	var snapshot map[string]any
	switch entity {
	case "category":
		snapshot, err = s.snapshotter.SnapshotCategory(entityID, userID)
	case "item":
		snapshot, err = s.snapshotter.SnapshotItem(entityID, userID)
	case "photo":
		snapshot, err = s.snapshotter.SnapshotPhoto(entityID, userID)
	}
	if err == nil && snapshot != nil {
		result.Current = snapshot
	}
}

// mapDomainError maps a domain error onto a sync status.
//
// The sentinels are matched first, with errors.Is: the appliers wrap what the
// services return with %w, so a wrapped sentinel is still the outcome the client has
// to act on, and it survives both the domain wrapper and the applier wrapper. A
// Postgres constraint that the domain path left untranslated is read from its
// SQLSTATE code, which states what the payload did without depending on the wording
// of a message. The substring scan below is a last resort for plain fmt.Errorf errors
// that carry neither a sentinel nor a constraint code; it is fragile by construction,
// because it depends on how a message happens to read, and it only reports the generic
// status a wrong payload deserves.
func (s *Service) mapDomainError(err error) MutationStatus {
	// The client read a version that no longer matches, so it has to pull the
	// entity and replay the change against the new one.
	if errors.Is(err, items.ErrVersionConflict) ||
		errors.Is(err, photos.ErrVersionConflict) ||
		errors.Is(err, categories.ErrVersionConflict) {
		return StatusConflict
	}

	// The target entity, or an entity the payload references, is not there. A
	// delete of an already deleted row lands here as well, which is why a retry of
	// a delete is reported as dependency_missing rather than as applied.
	if errors.Is(err, items.ErrItemNotFound) ||
		errors.Is(err, items.ErrInvalidCategory) ||
		errors.Is(err, photos.ErrPhotoNotFound) ||
		errors.Is(err, photos.ErrItemNotFound) ||
		errors.Is(err, categories.ErrCategoryNotFound) {
		return StatusDependencyMissing
	}

	// Rules the domain enforces on the tree itself: both are wrong payloads the
	// client has to correct, not something the client can retry into place.
	if errors.Is(err, categories.ErrCycleDetected) || errors.Is(err, categories.ErrCategoryInUse) {
		return StatusValidationError
	}

	// The items and photos services raise their own typed errors with an HTTP
	// status already attached, which says what the caller did wrong.
	var itemErr *items.AppError
	if errors.As(err, &itemErr) {
		return statusFromHTTPStatus(itemErr.Status)
	}

	var photoErr *photos.AppError
	if errors.As(err, &photoErr) {
		return statusFromHTTPStatus(photoErr.Status)
	}

	// A constraint that the domain path did not translate is still a fact about the
	// payload, not a server fault: a create retried onto an identity that already
	// exists, or a reference to an entity that is not there.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique or primary key: the identity is already taken
			return StatusConflict
		case "23503": // foreign key: the referenced entity does not belong to this user
			return StatusDependencyMissing
		case "23514": // check constraint: a value the schema rejects
			return StatusValidationError
		}
	}

	errStr := lowercase(err.Error())

	// Check for version conflict
	if containsStr(errStr, "version conflict") || containsStr(errStr, "optimistic lock") {
		return StatusConflict
	}

	// Check for validation errors
	if containsStr(errStr, "validation") || containsStr(errStr, "invalid") || containsStr(errStr, "required") || containsStr(errStr, "must be") {
		return StatusValidationError
	}

	// Check for missing dependencies
	if containsStr(errStr, "not found") || containsStr(errStr, "does not exist") || containsStr(errStr, "foreign key") || containsStr(errStr, "dependency") {
		return StatusDependencyMissing
	}

	// Check for ownership errors
	if containsStr(errStr, "not owned") || containsStr(errStr, "forbidden") || containsStr(errStr, "permission denied") {
		return StatusValidationError
	}

	return StatusValidationError
}

// statusFromHTTPStatus turns an HTTP status carried by a domain error into the sync
// status a client can act on. Everything that is neither a conflict nor a missing
// entity is a payload the client has to fix.
func statusFromHTTPStatus(status int) MutationStatus {
	switch status {
	case http.StatusConflict:
		return StatusConflict
	case http.StatusNotFound:
		return StatusDependencyMissing
	default:
		return StatusValidationError
	}
}

// containsStr checks if s contains sub.
func containsStr(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	if len(s) < len(sub) {
		return false
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// lowercase is a simple ASCII lowercase.
func lowercase(s string) string {
	result := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c = c + 32
		}
		result[i] = c
	}
	return string(result)
}
