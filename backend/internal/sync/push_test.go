package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// The status a push reports back is what the offline client acts on: conflict means
// pull the entity and replay the change against it, dependency_missing means an entity
// the payload refers to is not there, and validation_error means the payload itself is
// wrong. Those three outcomes used to be decided by reading the text of an error, which
// broke as soon as a service reworded a message. These cases pin the decision the way
// it is made now: sentinels first, then the constraint code, with the text scan left as
// the documented last resort.

func TestMapDomainError(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, nil, nil)

	tests := []struct {
		name string
		err  error
		want MutationStatus
	}{
		{
			name: "an item moved under the client",
			err:  fmt.Errorf("apply update: update item: %w", items.ErrVersionConflict),
			want: StatusConflict,
		},
		{
			name: "a photo reorder lost its guard",
			err:  fmt.Errorf("apply update: reorder photos: %w", photos.ErrVersionConflict),
			want: StatusConflict,
		},
		{
			name: "a category moved under the client",
			err:  fmt.Errorf("apply update: update category: %w", categories.ErrVersionConflict),
			want: StatusConflict,
		},
		{
			name: "the item the mutation names is gone",
			err:  fmt.Errorf("apply archive: %w", items.ErrItemNotFound),
			want: StatusDependencyMissing,
		},
		{
			name: "the payload points at a category that is not the caller's",
			err:  fmt.Errorf("apply create: %w", items.ErrInvalidCategory),
			want: StatusDependencyMissing,
		},
		{
			name: "the photo the mutation names is gone",
			err:  fmt.Errorf("apply delete: %w", photos.ErrPhotoNotFound),
			want: StatusDependencyMissing,
		},
		{
			name: "the item a photo belongs to is gone",
			err:  fmt.Errorf("apply create: %w", photos.ErrItemNotFound),
			want: StatusDependencyMissing,
		},
		{
			name: "the parent category is gone",
			err:  fmt.Errorf("apply create: %w", categories.ErrCategoryNotFound),
			want: StatusDependencyMissing,
		},
		{
			name: "a category moved into its own subtree",
			err:  fmt.Errorf("apply update: %w", categories.ErrCycleDetected),
			want: StatusValidationError,
		},
		{
			name: "a category still holds items",
			err:  fmt.Errorf("apply delete: %w", categories.ErrCategoryInUse),
			want: StatusValidationError,
		},
		{
			// The status the service attached is the outcome, and the message of a
			// typed conflict reads as nothing the text scan would recognise.
			name: "a typed conflict from the service",
			err:  fmt.Errorf("apply create: %w", items.ConflictError("an item with this identity already exists")),
			want: StatusConflict,
		},
		{
			name: "a typed validation failure from the service",
			err:  fmt.Errorf("apply update: %w", items.ValidationError("purchase_price needs a currency")),
			want: StatusValidationError,
		},
		{
			name: "a typed photo error answering not found",
			err:  fmt.Errorf("apply create: %w", &photos.AppError{Code: "not_found", Message: "photo is not ready", Status: http.StatusNotFound}),
			want: StatusDependencyMissing,
		},
		{
			name: "a retried create onto an identity that exists",
			err:  fmt.Errorf("apply create: %w", &pgconn.PgError{Code: "23505", ConstraintName: "items_pkey"}),
			want: StatusConflict,
		},
		{
			name: "a reference to an entity outside this account",
			err:  fmt.Errorf("apply create: %w", &pgconn.PgError{Code: "23503", ConstraintName: "item_photos_item_fk"}),
			want: StatusDependencyMissing,
		},
		{
			name: "a value the schema rejects",
			err:  fmt.Errorf("apply update: %w", &pgconn.PgError{Code: "23514", ConstraintName: "items_name_valid"}),
			want: StatusValidationError,
		},
		{
			name: "an error carrying no type information falls back on its wording",
			err:  errors.New("apply update: the payload is invalid"),
			want: StatusValidationError,
		},
		{
			name: "anything unrecognised is reported as a payload problem, never as applied",
			err:  errors.New("the connection was closed unexpectedly"),
			want: StatusValidationError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := svc.mapDomainError(tc.err); got != tc.want {
				t.Fatalf("status = %q, want %q (%v)", got, tc.want, tc.err)
			}
		})
	}
}

func TestStatusFromHTTPStatus(t *testing.T) {
	tests := []struct {
		status int
		want   MutationStatus
	}{
		{http.StatusConflict, StatusConflict},
		{http.StatusNotFound, StatusDependencyMissing},
		{http.StatusUnprocessableEntity, StatusValidationError},
		{http.StatusBadRequest, StatusValidationError},
		{http.StatusInternalServerError, StatusValidationError},
	}

	for _, tc := range tests {
		if got := statusFromHTTPStatus(tc.status); got != tc.want {
			t.Errorf("status %d mapped to %q, want %q", tc.status, got, tc.want)
		}
	}
}

// TestProcessOneMutationRejectsUnknownTypes covers the checks that run before any
// transaction is opened: an entity or a verb the server does not know is answered
// without touching the database, so the pool is deliberately nil here.
func TestProcessOneMutationRejectsUnknownTypes(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, nil, nil)
	entityID := uuid.New()

	unknownEntity := svc.processOneMutation(context.Background(), uuid.New(), Mutation{
		MutationID: uuid.New(),
		Entity:     "widget",
		EntityID:   entityID,
		Operation:  "create",
	})
	if unknownEntity.Status != StatusValidationError {
		t.Fatalf("unknown entity: status = %q, want %q", unknownEntity.Status, StatusValidationError)
	}
	if !strings.Contains(unknownEntity.Error, "widget") {
		t.Errorf("unknown entity: error = %q, want it to name the entity", unknownEntity.Error)
	}
	if unknownEntity.EntityID != entityID {
		t.Errorf("unknown entity: entity_id = %s, want it echoed back", unknownEntity.EntityID)
	}

	unknownOperation := svc.processOneMutation(context.Background(), uuid.New(), Mutation{
		MutationID: uuid.New(),
		Entity:     "item",
		EntityID:   entityID,
		Operation:  "multiply",
	})
	if unknownOperation.Status != StatusValidationError {
		t.Fatalf("unknown operation: status = %q, want %q", unknownOperation.Status, StatusValidationError)
	}
	if !strings.Contains(unknownOperation.Error, "multiply") {
		t.Errorf("unknown operation: error = %q, want it to name the operation", unknownOperation.Error)
	}
}

// TestProcessPushBatchLimitsAreLocal covers the two answers a batch gets before the
// server starts any work: an empty batch is accepted with an empty list, and an
// oversized batch is refused instead of being truncated, because a silently dropped
// mutation would leave the client's outbox with a hole in it.
func TestProcessPushBatchLimitsAreLocal(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, nil, nil)
	userID := uuid.New()

	empty, err := svc.processPush(context.Background(), userID, PushRequest{})
	if err != nil {
		t.Fatalf("empty batch: %v", err)
	}
	if len(empty.Results) != 0 {
		t.Fatalf("empty batch returned %d results, want 0", len(empty.Results))
	}

	tooMany := make([]Mutation, 0, maxMutationsPerPush+1)
	for i := 0; i <= maxMutationsPerPush; i++ {
		tooMany = append(tooMany, Mutation{
			MutationID:  uuid.New(),
			Entity:      "item",
			EntityID:    uuid.New(),
			Operation:   "archive",
			BaseVersion: 1,
		})
	}

	if _, err := svc.processPush(context.Background(), userID, PushRequest{Mutations: tooMany}); err == nil {
		t.Fatalf("a batch of %d mutations was accepted, want it refused", len(tooMany))
	} else if !strings.Contains(err.Error(), fmt.Sprintf("max %d", maxMutationsPerPush)) {
		t.Errorf("error = %q, want it to name the limit", err)
	}
}
