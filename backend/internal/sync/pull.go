package sync

import (
	"context"
	"fmt"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// PullSnapshotter provides snapshot data for pull responses.
type PullSnapshotter struct {
	catRepo   *categories.Repository
	itemRepo  *items.Repository
	photoRepo *photos.Repository
	pool      *database.Pool
}

// NewPullSnapshotter creates a new snapshotter.
func NewPullSnapshotter(catRepo *categories.Repository, itemRepo *items.Repository, photoRepo *photos.Repository) *PullSnapshotter {
	return &PullSnapshotter{
		catRepo:   catRepo,
		itemRepo:  itemRepo,
		photoRepo: photoRepo,
	}
}

// pullSnapshotter is an alias for the Snapshotter interface used in push.
type pullSnapshotter = PullSnapshotter

// GetChangeSnapshots retrieves full snapshots for the given changes.
// For deleted entities, returns tombstone payloads.
func (s *PullSnapshotter) GetChangeSnapshots(ctx context.Context, exec database.Executor, userID uuid.UUID, changes []SyncChange) ([]SyncChange, error) {
	if len(changes) == 0 {
		return changes, nil
	}

	result := make([]SyncChange, len(changes))
	for i, c := range changes {
		result[i] = c
		if c.Operation == "delete" {
			// Tombstone already has {"tombstone": true}
			continue
		}
		// For upsert, we need the full snapshot from the database
		snapshot, err := s.getSnapshot(ctx, exec, userID, c.Entity, c.EntityID)
		if err != nil {
			// If entity not found, treat as tombstone
			result[i].Payload = map[string]any{"tombstone": true}
			result[i].Operation = "delete"
		} else {
			result[i].Payload = snapshot
		}
	}

	return result, nil
}

// getSnapshot retrieves a full snapshot for an entity.
func (s *PullSnapshotter) getSnapshot(ctx context.Context, exec database.Executor, userID uuid.UUID, entity string, entityID uuid.UUID) (map[string]any, error) {
	switch entity {
	case "category":
		return s.snapshotCategory(ctx, exec, userID, entityID)
	case "item":
		return s.snapshotItem(ctx, exec, userID, entityID)
	case "photo":
		return s.snapshotPhoto(ctx, exec, userID, entityID)
	default:
		return nil, fmt.Errorf("unknown entity type for snapshot: %s", entity)
	}
}

// snapshotCategory creates a full category snapshot.
func (s *PullSnapshotter) snapshotCategory(ctx context.Context, exec database.Executor, userID, id uuid.UUID) (map[string]any, error) {
	if exec == nil {
		exec = s.pool
	}
	q := sqlc.NewFromExecutor(exec)

	cat, err := q.GetCategory(ctx, sqlc.GetCategoryParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return nil, fmt.Errorf("get category snapshot: %w", err)
	}

	return map[string]any{
		"entity_id":  cat.ID,
		"name":       cat.Name,
		"parent_id":  cat.ParentID,
		"version":    cat.Version,
		"sort_order": cat.SortOrder,
	}, nil
}

// putOptional adds a key to the snapshot only when the column holds a value. A
// NULL column is left out, which is how the same field is absent from a mutation
// payload, so the client cannot tell the two apart.
func putOptional[T any](payload map[string]any, key string, value *T) {
	if value != nil {
		payload[key] = *value
	}
}

// snapshotItem creates a full item snapshot.
func (s *PullSnapshotter) snapshotItem(ctx context.Context, exec database.Executor, userID, id uuid.UUID) (map[string]any, error) {
	if exec == nil {
		exec = s.pool
	}
	q := sqlc.NewFromExecutor(exec)

	item, err := q.GetItem(ctx, sqlc.GetItemParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return nil, fmt.Errorf("get item snapshot: %w", err)
	}

	payload := map[string]any{
		"entity_id":   item.ID,
		"category_id": item.CategoryID,
		"name":        item.Name,
		"version":     item.Version,
		"status":      item.Status,
	}

	putOptional(payload, "brand", item.Brand)
	putOptional(payload, "description", item.Description)
	putOptional(payload, "purchase_year", item.PurchaseYear)
	putOptional(payload, "purchase_price", item.PurchasePrice)
	putOptional(payload, "price_currency", item.PriceCurrency)
	putOptional(payload, "storage_location", item.StorageLocation)
	putOptional(payload, "season", item.Season)
	putOptional(payload, "color", item.Color)
	putOptional(payload, "size", item.Size)

	return payload, nil
}

// snapshotPhoto creates a full photo snapshot.
func (s *PullSnapshotter) snapshotPhoto(ctx context.Context, exec database.Executor, userID, id uuid.UUID) (map[string]any, error) {
	if exec == nil {
		exec = s.pool
	}
	q := sqlc.NewFromExecutor(exec)

	photo, err := q.GetPhoto(ctx, sqlc.GetPhotoParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return nil, fmt.Errorf("get photo snapshot: %w", err)
	}

	payload := map[string]any{
		"entity_id":  photo.ID,
		"item_id":    photo.ItemID,
		"version":    photo.Version,
		"status":     photo.Status,
		"sort_order": photo.SortOrder,
	}

	putOptional(payload, "mime_type", photo.MimeType)
	putOptional(payload, "size_bytes", photo.SizeBytes)
	putOptional(payload, "width", photo.Width)
	putOptional(payload, "height", photo.Height)
	putOptional(payload, "content_hash", photo.ContentHash)

	return payload, nil
}

// SnapshotCategory implements Snapshotter for categories.
func (s *PullSnapshotter) SnapshotCategory(id, userID uuid.UUID) (map[string]any, error) {
	ctx := context.Background()
	return s.snapshotCategory(ctx, s.pool, userID, id)
}

// SnapshotItem implements Snapshotter for items.
func (s *PullSnapshotter) SnapshotItem(id, userID uuid.UUID) (map[string]any, error) {
	ctx := context.Background()
	return s.snapshotItem(ctx, s.pool, userID, id)
}

// SnapshotPhoto implements Snapshotter for photos.
func (s *PullSnapshotter) SnapshotPhoto(id, userID uuid.UUID) (map[string]any, error) {
	ctx := context.Background()
	return s.snapshotPhoto(ctx, s.pool, userID, id)
}
