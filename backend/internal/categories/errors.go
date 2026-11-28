package categories

import "errors"

// Domain errors mapped onto HTTP statuses by the transport layer. The
// repository wraps the sqlc layer, so callers should match these with
// errors.Is rather than comparing error values directly.
var (
	// ErrCategoryNotFound is returned when the category does not exist, was
	// soft-deleted, or belongs to another user.
	ErrCategoryNotFound = errors.New("category not found")

	// ErrVersionConflict is returned when base_version no longer matches the
	// stored row version: someone else changed the category first.
	ErrVersionConflict = errors.New("category version conflict")

	// ErrCycleDetected is returned when moving a category would make its own
	// subtree its ancestor.
	ErrCycleDetected = errors.New("category cycle detected")

	// ErrCategoryInUse is returned when a category still has active items or
	// child categories and therefore cannot be deleted.
	ErrCategoryInUse = errors.New("category still in use")
)
