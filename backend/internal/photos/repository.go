package photos

import (
	"context"
	"fmt"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// Repository handles database operations for photos.
type Repository struct {
	pool *database.Pool
}

// NewRepository creates a new photos repository.
func NewRepository(pool *database.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create inserts a new photo metadata record. Nullable columns travel as the
// domain pointers, which the generated code maps to SQL NULL.
func (r *Repository) Create(ctx context.Context, exec database.Executor, photo Photo) (Photo, error) {
	q := sqlc.NewFromExecutor(exec)

	p, err := q.CreatePhoto(ctx, sqlc.CreatePhotoParams{
		ID:           photo.ID,
		ItemID:       photo.ItemID,
		UserID:       photo.UserID,
		SortOrder:    photo.SortOrder,
		Status:       string(photo.Status),
		ObjectKey:    photo.ObjectKey,
		ThumbnailKey: photo.ThumbnailKey,
		MimeType:     photo.MimeType,
		SizeBytes:    photo.SizeBytes,
		Width:        photo.Width,
		Height:       photo.Height,
		ContentHash:  photo.ContentHash,
		Version:      photo.Version,
	})
	if err != nil {
		return photo, fmt.Errorf("create photo: %w", err)
	}

	return toPhoto(p), nil
}

// GetByID returns a photo by ID with ownership check.
func (r *Repository) GetByID(ctx context.Context, exec database.Executor, id, userID uuid.UUID) (Photo, error) {
	q := sqlc.NewFromExecutor(exec)

	p, err := q.GetPhoto(ctx, sqlc.GetPhotoParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return Photo{}, fmt.Errorf("get photo: %w", err)
	}

	return toPhoto(p), nil
}

// GetByItem returns all photos for an item.
func (r *Repository) GetByItem(ctx context.Context, exec database.Executor, itemID, userID uuid.UUID) ([]Photo, error) {
	q := sqlc.NewFromExecutor(exec)

	photos, err := q.GetPhotoByItem(ctx, sqlc.GetPhotoByItemParams{
		ItemID: itemID,
		UserID: userID,
	})
	if err != nil {
		return nil, fmt.Errorf("get photos by item: %w", err)
	}

	result := make([]Photo, len(photos))
	for i, p := range photos {
		result[i] = toPhoto(p)
	}

	return result, nil
}

// Update updates a photo metadata record with a version check.
//
// userID is passed separately because the owner of the row is never derived from
// the payload being written. patch.ID is the photo id, and using it as the owner
// made every UPDATE match zero rows.
//
// A nil pointer means "absent" and arrives as SQL NULL, which the COALESCE in
// UpdatePhoto reads as "keep the stored value".
func (r *Repository) Update(ctx context.Context, exec database.Executor, userID uuid.UUID, patch PhotoPatch) (Photo, error) {
	q := sqlc.NewFromExecutor(exec)

	// Status is stored as text but the domain keeps it as its own type, so this is
	// the one field that needs a conversion rather than a pass-through.
	var status *string
	if patch.Status != nil {
		s := string(*patch.Status)
		status = &s
	}

	p, err := q.UpdatePhoto(ctx, sqlc.UpdatePhotoParams{
		ID:              patch.ID,
		UserID:          userID,
		Status:          status,
		ObjectKey:       patch.ObjectKey,
		ThumbnailKey:    patch.ThumbnailKey,
		MimeType:        patch.MimeType,
		SizeBytes:       patch.SizeBytes,
		Width:           patch.Width,
		Height:          patch.Height,
		ContentHash:     patch.ContentHash,
		ProcessingError: patch.ProcessingError,
		Version:         patch.BaseVersion,
	})
	if err != nil {
		return Photo{}, fmt.Errorf("update photo: %w", err)
	}

	return toPhoto(p), nil
}

// SoftDelete marks a photo as deleted.
func (r *Repository) SoftDelete(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) error {
	q := sqlc.NewFromExecutor(exec)

	_, err := q.SoftDeletePhoto(ctx, sqlc.SoftDeletePhotoParams{
		ID:      id,
		UserID:  userID,
		Version: version,
	})
	if err != nil {
		return fmt.Errorf("soft delete photo: %w", err)
	}

	return nil
}

// UpdateSortOrder updates the sort order of a photo.
func (r *Repository) UpdateSortOrder(ctx context.Context, exec database.Executor, id, userID uuid.UUID, sortOrder int32, version int64) (Photo, error) {
	q := sqlc.NewFromExecutor(exec)

	p, err := q.UpdatePhotoSortOrder(ctx, sqlc.UpdatePhotoSortOrderParams{
		ID:        id,
		UserID:    userID,
		SortOrder: sortOrder,
		Version:   version,
	})
	if err != nil {
		return Photo{}, fmt.Errorf("update photo sort order: %w", err)
	}

	return toPhoto(p), nil
}

// toPhoto converts the generated row to domain Photo. The generated model is
// named after the table, item_photos, and uses pointers for nullable columns,
// which is what the domain type stores.
func toPhoto(p sqlc.ItemPhoto) Photo {
	return Photo{
		ID:              p.ID,
		ItemID:          p.ItemID,
		UserID:          p.UserID,
		SortOrder:       p.SortOrder,
		Status:          PhotoStatus(p.Status),
		ObjectKey:       p.ObjectKey,
		ThumbnailKey:    p.ThumbnailKey,
		MimeType:        p.MimeType,
		SizeBytes:       p.SizeBytes,
		Width:           p.Width,
		Height:          p.Height,
		ContentHash:     p.ContentHash,
		ProcessingError: p.ProcessingError,
		Version:         p.Version,
		DeletedAt:       p.DeletedAt,
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
	}
}
