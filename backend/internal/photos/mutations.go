package photos

import (
	"context"
	"fmt"

	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// The photo appliers follow the same rule as the item ones: a synced mutation goes
// through the service, never straight to the repository, so ownership, the version
// guard and the journal record are applied the same way as over REST. Each applier
// returns the version the row ended on, which is the number the push response reports
// back to the client and the client replays its outbox against.
//
// Payload values are decoded JSON, which is why they are read through the
// changejournal.Payload* helpers instead of type assertions that would only ever
// fail with the zero value.

// ApplyCreate applies a create mutation from the sync protocol.
func ApplyCreate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("photo create for %s: payload is required", mutation.EntityID)
	}

	itemID, ok := changejournal.PayloadUUID(payload, "item_id")
	if !ok {
		return 0, fmt.Errorf("photo create: item_id refers to an item that was not found")
	}

	// A mobile client creates the photo row first and uploads the bytes later, so
	// the identity of the row is the one the client generated.
	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("photo create: entity_id is required")
	}

	sortOrder, _ := changejournal.PayloadInt32(payload, "sort_order")

	input := PhotoInput{
		ID:        &entityID,
		ItemID:    itemID,
		SortOrder: sortOrder,
	}

	created, err := svc.Create(ctx, tx, userID, itemID, input)
	if err != nil {
		return 0, fmt.Errorf("apply create: %w", err)
	}

	return created.Version, nil
}

// ApplyUpdate applies an update mutation from the sync protocol.
func ApplyUpdate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("photo update for %s: payload is required", mutation.EntityID)
	}

	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("photo update: entity_id is required")
	}

	var patch PhotoPatch
	patch.ID = entityID
	patch.BaseVersion = changejournal.BaseVersion(payload, mutation.EntityVersion)

	if status, ok := changejournal.PayloadString(payload, "status"); ok {
		s := PhotoStatus(status)
		patch.Status = &s
	}
	if objectKey, ok := changejournal.PayloadString(payload, "object_key"); ok {
		patch.ObjectKey = &objectKey
	}
	if thumbnailKey, ok := changejournal.PayloadString(payload, "thumbnail_key"); ok {
		patch.ThumbnailKey = &thumbnailKey
	}
	if mimeType, ok := changejournal.PayloadString(payload, "mime_type"); ok {
		patch.MimeType = &mimeType
	}
	if sizeBytes, ok := changejournal.PayloadInt64(payload, "size_bytes"); ok {
		patch.SizeBytes = &sizeBytes
	}
	if width, ok := changejournal.PayloadInt32(payload, "width"); ok {
		patch.Width = &width
	}
	if height, ok := changejournal.PayloadInt32(payload, "height"); ok {
		patch.Height = &height
	}
	if contentHash, ok := changejournal.PayloadString(payload, "content_hash"); ok {
		patch.ContentHash = &contentHash
	}
	if processingError, ok := changejournal.PayloadString(payload, "processing_error"); ok {
		patch.ProcessingError = &processingError
	}

	updated, err := svc.Update(ctx, tx, userID, patch)
	if err != nil {
		return 0, fmt.Errorf("apply update: %w", err)
	}

	return updated.Version, nil
}

// ApplyDelete applies a delete mutation from the sync protocol.
//
// The service reads the row itself, so the ownership check is not repeated here,
// and the version the delete is guarded on comes from base_version rather than
// from EntityVersion, which the sync layer already advanced past the stored value.
func ApplyDelete(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	version := changejournal.BaseVersion(mutation.Payload, mutation.EntityVersion)

	if err := svc.SoftDelete(ctx, tx, mutation.EntityID, userID, version); err != nil {
		return 0, fmt.Errorf("apply delete: %w", err)
	}

	// The guard matched the stored version and the soft delete bumped it by one.
	return version + 1, nil
}

// CheckProcessedMutation reports whether a mutation was already applied.
//
// The push handler does this bookkeeping itself inside the mutation transaction;
// these two helpers exist for other transports that want the same idempotency
// record, and they must store the same request_hash the replay comparison reads.
func CheckProcessedMutation(ctx context.Context, tx database.Tx, mutationID uuid.UUID, userID uuid.UUID) (bool, error) {
	q := sqlc.NewFromTx(tx)

	_, err := q.GetProcessedMutation(ctx, sqlc.GetProcessedMutationParams{
		UserID:     userID,
		MutationID: mutationID,
	})
	if err != nil {
		if err == sqlc.ErrNotFound {
			return false, nil
		}
		return false, fmt.Errorf("check processed mutation: %w", err)
	}

	return true, nil
}

// RecordProcessedMutation marks a mutation as processed, together with the hash of
// the payload it was applied from. Without that hash a replay can never match the
// stored record and is rejected as a reused mutation id.
func RecordProcessedMutation(ctx context.Context, tx database.Tx, mutationID uuid.UUID, userID uuid.UUID, requestHash string, entity string, entityID uuid.UUID, result map[string]any) error {
	q := sqlc.NewFromTx(tx)

	err := q.CreateProcessedMutation(ctx, sqlc.CreateProcessedMutationParams{
		UserID:      userID,
		MutationID:  mutationID,
		RequestHash: requestHash,
		Entity:      entity,
		EntityID:    entityID,
		Result:      result,
	})
	if err != nil {
		return fmt.Errorf("record processed mutation: %w", err)
	}

	return nil
}
