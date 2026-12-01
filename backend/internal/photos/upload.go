package photos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// UploadPipeline handles the full photo upload lifecycle.
type UploadPipeline struct {
	repo    *Repository
	store   storage.PhotoStorage
	journal *changejournal.Writer
	pool    *database.Pool
}

// NewUploadPipeline creates a new upload pipeline.
func NewUploadPipeline(repo *Repository, store storage.PhotoStorage, journal *changejournal.Writer, pool *database.Pool) *UploadPipeline {
	return &UploadPipeline{repo: repo, store: store, journal: journal, pool: pool}
}

// UploadPhoto performs a full upload pipeline for web clients.
// It validates, normalizes, creates thumbnails, and saves to storage.
func (p *UploadPipeline) UploadPhoto(ctx context.Context, userID, itemID uuid.UUID, file io.Reader, sortOrder int32) (Photo, error) {
	if sortOrder < 0 {
		return Photo{}, ValidationError("sort_order must be zero or greater")
	}

	// Read and validate file size
	data, err := ReadLimited(file, MaxUploadSize)
	if err != nil {
		return Photo{}, fmt.Errorf("read file: %w", err)
	}

	// Validate image content
	if err := ValidateImage(data); err != nil {
		return Photo{}, fmt.Errorf("validate image: %w", err)
	}

	// Decode to get dimensions
	width, height, err := DecodeImage(data)
	if err != nil {
		return Photo{}, fmt.Errorf("decode image: %w", err)
	}

	// Normalize to JPEG
	normalized, err := NormalizeJPEG(data)
	if err != nil {
		return Photo{}, fmt.Errorf("normalize JPEG: %w", err)
	}

	// Create thumbnail
	thumbnail, err := CreateThumbnail(normalized, MaxThumbnailSide)
	if err != nil {
		return Photo{}, fmt.Errorf("create thumbnail: %w", err)
	}

	// Compute content hash
	hash := sha256.Sum256(normalized)
	contentHash := fmt.Sprintf("%x", hash)

	// Generate photo ID
	photoID := uuid.New()

	// Build storage keys
	keyBuilder := &StorageKeyBuilder{
		UserID:  userID,
		ItemID:  itemID,
		PhotoID: photoID,
	}
	objectKey := keyBuilder.OriginalKey()
	thumbnailKey := keyBuilder.ThumbnailKey()

	// Save to storage (outside transaction)
	if err := p.store.Save(ctx, objectKey, bytes.NewReader(normalized)); err != nil {
		return Photo{}, fmt.Errorf("save original: %w", err)
	}

	if err := p.store.Save(ctx, thumbnailKey, bytes.NewReader(thumbnail)); err != nil {
		// Compensating: delete original
		_ = p.store.Delete(ctx, objectKey)
		return Photo{}, fmt.Errorf("save thumbnail: %w", err)
	}

	// Create photo metadata together with its journal record, in one transaction.
	// Written one after the other against the pool, a failure in between leaves a
	// photo the journal never saw, and a photo that is not in the journal is
	// invisible to every other device.
	newPhoto := Photo{
		ID:           photoID,
		ItemID:       itemID,
		UserID:       userID,
		SortOrder:    sortOrder,
		Status:       PhotoStatusReady,
		ObjectKey:    &objectKey,
		ThumbnailKey: &thumbnailKey,
		MimeType:     strPtr("image/jpeg"),
		SizeBytes:    int64Ptr(int64(len(normalized))),
		Width:        int32Ptr(int32(width)),
		Height:       int32Ptr(int32(height)),
		ContentHash:  &contentHash,
		Version:      1,
		CreatedAt:    txCreatedAt(),
		UpdatedAt:    txCreatedAt(),
	}

	var photo Photo
	if err := database.WithTransaction(ctx, p.pool, func(ctx context.Context, tx pgx.Tx) error {
		exec := database.NewTxWrapper(tx)

		created, err := p.repo.Create(ctx, exec, newPhoto)
		if err != nil {
			return err
		}
		photo = created

		return p.journal.WriteRecord(ctx, exec, changejournal.Change{
			UserID:        userID,
			Entity:        "photo",
			EntityID:      created.ID,
			Operation:     "upsert",
			EntityVersion: created.Version,
			Payload:       photoToPayload(created),
		})
	}); err != nil {
		// The image bytes were stored outside the transaction, so the compensation
		// is a manual delete: nothing references them any more.
		_ = p.store.Delete(ctx, objectKey)
		_ = p.store.Delete(ctx, thumbnailKey)
		return Photo{}, fmt.Errorf("create photo: %w", err)
	}

	return photo, nil
}

// UploadContent performs an idempotent content upload for mobile clients.
// The photo metadata must already exist with status awaiting_upload.
func (p *UploadPipeline) UploadContent(ctx context.Context, userID uuid.UUID, photoID uuid.UUID, file io.Reader) (Photo, error) {
	// Read and validate file size
	data, err := ReadLimited(file, MaxUploadSize)
	if err != nil {
		return Photo{}, fmt.Errorf("read file: %w", err)
	}

	// Validate image content
	if err := ValidateImage(data); err != nil {
		return Photo{}, fmt.Errorf("validate image: %w", err)
	}

	// Read the row through the same ownership check every photo path uses, so a
	// photo of another user answers as missing rather than as forbidden.
	photo, err := p.repo.GetByID(ctx, p.pool, photoID, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Photo{}, fmt.Errorf("photo %s: %w", photoID, ErrPhotoNotFound)
		}
		return Photo{}, fmt.Errorf("get photo: %w", err)
	}

	// An upload that repeats after the row is already ready is a retry, not a new
	// upload: the stored content and version stay as they are, so the client can
	// replay the request without bumping the version or duplicating a journal
	// record.
	if photo.Status == PhotoStatusReady {
		return photo, nil
	}

	// Decode to get dimensions
	width, height, err := DecodeImage(data)
	if err != nil {
		return Photo{}, fmt.Errorf("decode image: %w", err)
	}

	// Normalize to JPEG
	normalized, err := NormalizeJPEG(data)
	if err != nil {
		return Photo{}, fmt.Errorf("normalize JPEG: %w", err)
	}

	// Create thumbnail
	thumbnail, err := CreateThumbnail(normalized, MaxThumbnailSide)
	if err != nil {
		return Photo{}, fmt.Errorf("create thumbnail: %w", err)
	}

	// Compute content hash
	hash := sha256.Sum256(normalized)
	contentHash := fmt.Sprintf("%x", hash)

	// Use existing keys or generate new ones
	objectKey := photo.ObjectKey
	thumbnailKey := photo.ThumbnailKey
	if objectKey == nil {
		keyBuilder := &StorageKeyBuilder{
			UserID:  userID,
			ItemID:  photo.ItemID,
			PhotoID: photoID,
		}
		objectKey = strPtr(keyBuilder.OriginalKey())
		thumbnailKey = strPtr(keyBuilder.ThumbnailKey())
	}

	// Save to storage (outside transaction)
	if err := p.store.Save(ctx, *objectKey, bytes.NewReader(normalized)); err != nil {
		return Photo{}, fmt.Errorf("save original: %w", err)
	}

	if err := p.store.Save(ctx, *thumbnailKey, bytes.NewReader(thumbnail)); err != nil {
		_ = p.store.Delete(ctx, *objectKey)
		return Photo{}, fmt.Errorf("save thumbnail: %w", err)
	}

	// BaseVersion is the version this row had when it was read: the update is
	// guarded on it, so a row someone changed in the meantime is not overwritten.
	patch := PhotoPatch{
		ID:           photoID,
		BaseVersion:  photo.Version,
		Status:       photoStatusPtr(PhotoStatusReady),
		ObjectKey:    objectKey,
		ThumbnailKey: thumbnailKey,
		MimeType:     strPtr("image/jpeg"),
		SizeBytes:    int64Ptr(int64(len(normalized))),
		Width:        int32Ptr(int32(width)),
		Height:       int32Ptr(int32(height)),
		ContentHash:  &contentHash,
	}

	// Update photo metadata together with its journal record, in one transaction.
	var updated Photo
	if err := database.WithTransaction(ctx, p.pool, func(ctx context.Context, tx pgx.Tx) error {
		exec := database.NewTxWrapper(tx)

		saved, err := p.repo.Update(ctx, exec, userID, patch)
		if err != nil {
			return err
		}
		updated = saved

		return p.journal.WriteRecord(ctx, exec, changejournal.Change{
			UserID:        userID,
			Entity:        "photo",
			EntityID:      saved.ID,
			Operation:     "upsert",
			EntityVersion: saved.Version,
			Payload:       photoToPayload(saved),
		})
	}); err != nil {
		// The bytes were written outside the transaction; remove them because the
		// row that would have referenced them was not written.
		_ = p.store.Delete(ctx, *objectKey)
		_ = p.store.Delete(ctx, *thumbnailKey)
		if errors.Is(err, sqlc.ErrNotFound) {
			// The guarded UPDATE matched no row: the version moved on while the
			// content was being processed.
			return Photo{}, fmt.Errorf("photo %s changed while uploading: %w", photoID, ErrVersionConflict)
		}
		return Photo{}, fmt.Errorf("update photo: %w", err)
	}

	return updated, nil
}

// Helper functions
func strPtr(s string) *string {
	return &s
}

func int64Ptr(i int64) *int64 {
	return &i
}

func int32Ptr(i int32) *int32 {
	return &i
}

func photoStatusPtr(s PhotoStatus) *PhotoStatus {
	return &s
}

func txCreatedAt() time.Time {
	return time.Now().UTC()
}
