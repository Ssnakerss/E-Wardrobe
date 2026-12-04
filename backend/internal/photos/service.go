package photos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
	"github.com/google/uuid"
)

// Service handles business logic for photos.
type Service struct {
	repo    *Repository
	store   storage.PhotoStorage
	journal *changejournal.Writer
	tmpDir  string
}

// NewService creates a new photos service.
func NewService(repo *Repository, store storage.PhotoStorage, journal *changejournal.Writer, tmpDir string) *Service {
	return &Service{repo: repo, store: store, journal: journal, tmpDir: tmpDir}
}

// Create creates a new photo metadata record with awaiting_upload status.
//
// The item is not checked for ownership here: the composite foreign key
// item_photos_item_fk references items(id, user_id), so an item of another user
// cannot be referenced at all, and the resulting row is owned by userID.
func (s *Service) Create(ctx context.Context, exec database.Executor, userID, itemID uuid.UUID, input PhotoInput) (Photo, error) {
	if input.SortOrder < 0 {
		return Photo{}, ValidationError("sort_order must be zero or greater")
	}

	// A synced create carries the identity the client generated offline, so the
	// photo keeps one id on every device. A plain REST create has no id and gets a
	// fresh server-side UUID.
	id := uuid.New()
	if input.ID != nil && *input.ID != uuid.Nil {
		id = *input.ID
	}

	photo := Photo{
		ID:        id,
		ItemID:    itemID,
		UserID:    userID,
		SortOrder: input.SortOrder,
		Status:    PhotoStatusAwaitingUpload,
		Version:   1,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	photo, err := s.repo.Create(ctx, exec, photo)
	if err != nil {
		return Photo{}, fmt.Errorf("create photo: %w", err)
	}

	// Write to change journal
	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "photo",
		EntityID:      photo.ID,
		Operation:     "upsert",
		EntityVersion: photo.Version,
		Payload:       photoToPayload(photo),
	})
	if err != nil {
		return photo, fmt.Errorf("write journal: %w", err)
	}

	return photo, nil
}

// GetByID returns a photo by ID with ownership check.
func (s *Service) GetByID(ctx context.Context, exec database.Executor, id, userID uuid.UUID) (Photo, error) {
	photo, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Photo{}, fmt.Errorf("photo %s: %w", id, ErrPhotoNotFound)
		}
		return Photo{}, fmt.Errorf("get photo: %w", err)
	}
	return photo, nil
}

// ListByItem returns all photos for an item.
func (s *Service) ListByItem(ctx context.Context, exec database.Executor, itemID, userID uuid.UUID) ([]Photo, error) {
	return s.repo.GetByItem(ctx, exec, itemID, userID)
}

// ListByItems returns all photos for several items, grouped by item ID.
func (s *Service) ListByItems(ctx context.Context, exec database.Executor, itemIDs []uuid.UUID, userID uuid.UUID) (map[uuid.UUID][]Photo, error) {
	return s.repo.GetByItems(ctx, exec, itemIDs, userID)
}

// Update applies a partial update to a photo under optimistic concurrency. As with
// items, base_version says which version the caller read; without it a blind write
// would overwrite a change made elsewhere.
func (s *Service) Update(ctx context.Context, exec database.Executor, userID uuid.UUID, patch PhotoPatch) (Photo, error) {
	if patch.BaseVersion < 1 {
		return Photo{}, ValidationError("base_version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, patch.ID, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Photo{}, fmt.Errorf("photo %s: %w", patch.ID, ErrPhotoNotFound)
		}
		return Photo{}, fmt.Errorf("get photo: %w", err)
	}

	if patch.BaseVersion != existing.Version {
		return Photo{}, fmt.Errorf("base_version %d, current version %d: %w", patch.BaseVersion, existing.Version, ErrVersionConflict)
	}

	// status is NOT NULL and an absent field keeps the stored value, so an empty
	// string cannot be honored and means "leave it alone".
	if patch.Status != nil && *patch.Status == "" {
		patch.Status = nil
	}

	if err := validatePhotoPatch(existing, patch); err != nil {
		return Photo{}, err
	}

	updated, err := s.repo.Update(ctx, exec, userID, patch)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			// The version matched when it was checked and did not match by the time
			// the guarded UPDATE ran, so another write won the race.
			return Photo{}, fmt.Errorf("photo %s changed while updating: %w", patch.ID, ErrVersionConflict)
		}
		return Photo{}, fmt.Errorf("update photo: %w", err)
	}

	// Write to change journal
	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "photo",
		EntityID:      updated.ID,
		Operation:     "upsert",
		EntityVersion: updated.Version,
		Payload:       photoToPayload(updated),
	})
	if err != nil {
		return updated, fmt.Errorf("write journal: %w", err)
	}

	return updated, nil
}

// SoftDelete marks a photo as deleted.
func (s *Service) SoftDelete(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) error {
	if version < 1 {
		return ValidationError("version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return fmt.Errorf("photo %s: %w", id, ErrPhotoNotFound)
		}
		return fmt.Errorf("get photo: %w", err)
	}

	if version != existing.Version {
		return fmt.Errorf("version %d, current version %d: %w", version, existing.Version, ErrVersionConflict)
	}

	if err := s.repo.SoftDelete(ctx, exec, id, userID, version); err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return fmt.Errorf("photo %s changed while deleting: %w", id, ErrVersionConflict)
		}
		return fmt.Errorf("soft delete photo: %w", err)
	}

	// Write tombstone to journal
	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "photo",
		EntityID:      id,
		Operation:     "delete",
		EntityVersion: existing.Version + 1,
		Payload:       map[string]any{"tombstone": true},
	})
	if err != nil {
		return fmt.Errorf("write tombstone: %w", err)
	}

	return nil
}

// UpdateSortOrder updates the sort order of a single photo.
func (s *Service) UpdateSortOrder(ctx context.Context, exec database.Executor, userID uuid.UUID, id uuid.UUID, sortOrder int32, version int64) (Photo, error) {
	if version < 1 {
		return Photo{}, ValidationError("version is required and must be greater than or equal to 1")
	}
	if sortOrder < 0 {
		return Photo{}, ValidationError("sort_order must be zero or greater")
	}

	existing, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Photo{}, fmt.Errorf("photo %s: %w", id, ErrPhotoNotFound)
		}
		return Photo{}, fmt.Errorf("get photo: %w", err)
	}

	if version != existing.Version {
		return Photo{}, fmt.Errorf("version %d, current version %d: %w", version, existing.Version, ErrVersionConflict)
	}

	updated, err := s.repo.UpdateSortOrder(ctx, exec, id, userID, sortOrder, version)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Photo{}, fmt.Errorf("photo %s changed while updating: %w", id, ErrVersionConflict)
		}
		return Photo{}, fmt.Errorf("update photo sort order: %w", err)
	}

	// Write to change journal
	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "photo",
		EntityID:      updated.ID,
		Operation:     "upsert",
		EntityVersion: updated.Version,
		Payload:       photoToPayload(updated),
	})
	if err != nil {
		return updated, fmt.Errorf("write journal: %w", err)
	}

	return updated, nil
}

// UpdatePhotoOrderBatch sets the sort order of several photos of one item in a
// single transaction. Every photo that actually changes gets its own journal
// record: a reorder that is not in the journal is a change other devices will
// never see, which is the failure this path had before.
func (s *Service) UpdatePhotoOrderBatch(ctx context.Context, exec database.Executor, userID, itemID uuid.UUID, orders []PhotoOrder) error {
	seen := make(map[uuid.UUID]struct{}, len(orders))
	for _, order := range orders {
		if order.SortOrder < 0 {
			return ValidationError("sort_order must be zero or greater")
		}
		if _, duplicate := seen[order.ID]; duplicate {
			return ValidationError("photo " + order.ID.String() + " appears more than once")
		}
		seen[order.ID] = struct{}{}
	}

	for _, order := range orders {
		photo, err := s.repo.GetByID(ctx, exec, order.ID, userID)
		if err != nil {
			if errors.Is(err, sqlc.ErrNotFound) {
				// The same answer for "not yours" and "does not exist" keeps the
				// endpoint from confirming someone else's photo id.
				return fmt.Errorf("photo %s: %w", order.ID, ErrPhotoNotFound)
			}
			return fmt.Errorf("get photo: %w", err)
		}
		if photo.ItemID != itemID {
			// A photo of another item is reported as missing for the same reason.
			return fmt.Errorf("photo %s: %w", order.ID, ErrPhotoNotFound)
		}

		guard := order.Version
		if guard < 1 {
			// The reorder body does not always name a version per photo. The row was
			// just read inside this transaction, so guarding on that version keeps the
			// batch isolated without forcing every client to track photo versions.
			guard = photo.Version
		}
		if guard != photo.Version {
			return fmt.Errorf("photo %s version %d, current version %d: %w", order.ID, guard, photo.Version, ErrVersionConflict)
		}

		if photo.SortOrder == order.SortOrder {
			// Nothing to do: no version bump and no journal record for a no-op.
			continue
		}

		updated, err := s.repo.UpdateSortOrder(ctx, exec, order.ID, userID, order.SortOrder, photo.Version)
		if err != nil {
			if errors.Is(err, sqlc.ErrNotFound) {
				return fmt.Errorf("photo %s changed while reordering: %w", order.ID, ErrVersionConflict)
			}
			return fmt.Errorf("update photo %s sort order: %w", order.ID, err)
		}

		if err := s.journal.WriteRecord(ctx, exec, changejournal.Change{
			UserID:        userID,
			Entity:        "photo",
			EntityID:      updated.ID,
			Operation:     "upsert",
			EntityVersion: updated.Version,
			Payload:       photoToPayload(updated),
		}); err != nil {
			return fmt.Errorf("write journal: %w", err)
		}
	}

	return nil
}

// GetContent returns a reader for the photo content of the requested variant.
//
// The reader is whatever the storage backend produces, so it seeks when the backend
// can seek, and the caller must take the length of the bytes from the reader: the
// size_bytes column describes the original even when variant=thumbnail serves a
// smaller, separately stored file.
func (s *Service) GetContent(ctx context.Context, exec database.Executor, id, userID uuid.UUID, variant string) (io.ReadCloser, error) {
	photo, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return nil, fmt.Errorf("photo %s: %w", id, ErrPhotoNotFound)
		}
		return nil, fmt.Errorf("get photo: %w", err)
	}

	// Determine which key to use
	var key string
	switch variant {
	case "thumbnail":
		if photo.ThumbnailKey == nil {
			// No thumbnail stored yet: for the client this is the same as a missing
			// photo, and a 404 is the answer an offline client can act on.
			return nil, fmt.Errorf("photo %s thumbnail: %w", id, ErrPhotoNotFound)
		}
		key = *photo.ThumbnailKey
	case "original", "":
		if photo.ObjectKey == nil {
			return nil, fmt.Errorf("photo %s original: %w", id, ErrPhotoNotFound)
		}
		key = *photo.ObjectKey
	default:
		return nil, ValidationError("invalid variant: must be original or thumbnail")
	}

	rc, err := s.store.Open(ctx, key)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// The row says the bytes exist but the storage does not have them, which
			// the client cannot distinguish from a photo it should not ask for.
			return nil, fmt.Errorf("photo %s content %s: %w", id, key, ErrPhotoNotFound)
		}
		return nil, fmt.Errorf("open photo content: %w", err)
	}

	return rc, nil
}

// TemporaryFile creates a temporary file for the upload pipeline.
func (s *Service) TemporaryFile() (*os.File, error) {
	if s.tmpDir == "" {
		var err error
		s.tmpDir, err = os.MkdirTemp("", "wardrobe_photos_")
		if err != nil {
			return nil, fmt.Errorf("create temp dir: %w", err)
		}
	}

	f, err := os.CreateTemp(s.tmpDir, "upload_*.jpg")
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}

	return f, nil
}

// CleanupTemp removes temporary files.
func (s *Service) CleanupTemp() error {
	if s.tmpDir != "" {
		return os.RemoveAll(s.tmpDir)
	}
	return nil
}

// GetTempDir returns the temp directory path.
func (s *Service) GetTempDir() string {
	return s.tmpDir
}

// EnsureTempDir creates the temp directory if it doesn't exist.
func (s *Service) EnsureTempDir() error {
	if s.tmpDir == "" {
		dir, err := os.MkdirTemp("", "wardrobe_photos_")
		if err != nil {
			return fmt.Errorf("create temp dir: %w", err)
		}
		s.tmpDir = dir
	}

	if _, err := os.Stat(s.tmpDir); os.IsNotExist(err) {
		if err := os.MkdirAll(s.tmpDir, 0755); err != nil {
			return fmt.Errorf("create temp dir: %w", err)
		}
	}

	return nil
}

// validatePhotoPatch checks the fields of a photo update against the constraints
// the item_photos table enforces, so an invalid write is a validation error instead
// of a database constraint violation that would answer as a 500. The row that
// matters is the stored photo with the patch applied, because a patch only carries
// the fields the caller sent.
func validatePhotoPatch(existing Photo, patch PhotoPatch) error {
	if patch.Status != nil && !validPhotoStatus(*patch.Status) {
		return ValidationError("invalid status: must be awaiting_upload, processing, ready or failed")
	}
	if patch.SizeBytes != nil && *patch.SizeBytes < 0 {
		return ValidationError("size_bytes must be zero or greater")
	}
	if patch.Width != nil && *patch.Width <= 0 {
		return ValidationError("width must be greater than zero")
	}
	if patch.Height != nil && *patch.Height <= 0 {
		return ValidationError("height must be greater than zero")
	}

	status := existing.Status
	if patch.Status != nil {
		status = *patch.Status
	}
	if status != PhotoStatusReady {
		return nil
	}

	// item_photos_ready_complete: a row only satisfies status 'ready' once the
	// content fields are stored, and the upload pipeline is what stores them.
	missing := make([]string, 0, 6)
	if patch.ObjectKey == nil && existing.ObjectKey == nil {
		missing = append(missing, "object_key")
	}
	if patch.ThumbnailKey == nil && existing.ThumbnailKey == nil {
		missing = append(missing, "thumbnail_key")
	}
	if patch.MimeType == nil && existing.MimeType == nil {
		missing = append(missing, "mime_type")
	}
	if patch.SizeBytes == nil && existing.SizeBytes == nil {
		missing = append(missing, "size_bytes")
	}
	if patch.Width == nil && existing.Width == nil {
		missing = append(missing, "width")
	}
	if patch.Height == nil && existing.Height == nil {
		missing = append(missing, "height")
	}
	if len(missing) > 0 {
		return ValidationError("invalid status ready: " + strings.Join(missing, ", ") + " are required before a photo can be ready")
	}

	return nil
}

// validPhotoStatus reports whether status is one of the values the
// item_photos_status_valid CHECK accepts.
func validPhotoStatus(status PhotoStatus) bool {
	switch status {
	case PhotoStatusAwaitingUpload, PhotoStatusProcessing, PhotoStatusReady, PhotoStatusFailed:
		return true
	default:
		return false
	}
}

// photoToPayload converts a photo to a journal payload map.
func photoToPayload(p Photo) map[string]any {
	return map[string]any{
		"entity_id":    p.ID,
		"item_id":      p.ItemID,
		"sort_order":   p.SortOrder,
		"status":       string(p.Status),
		"mime_type":    p.MimeType,
		"size_bytes":   p.SizeBytes,
		"width":        p.Width,
		"height":       p.Height,
		"content_hash": p.ContentHash,
		"version":      p.Version,
	}
}

// ObjectKey returns the storage key for the original photo.
func ObjectKey(userID, itemID, photoID uuid.UUID) string {
	return filepath.Join("users", userID.String(), "items", itemID.String(), photoID.String(), "original.jpg")
}

// ThumbnailKey returns the storage key for the thumbnail.
func ThumbnailKey(userID, itemID, photoID uuid.UUID) string {
	return filepath.Join("users", userID.String(), "items", itemID.String(), photoID.String(), "thumbnail.jpg")
}
