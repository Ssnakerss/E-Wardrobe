package items

import (
	"context"
	"fmt"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// Repository handles database operations for items.
type Repository struct {
	pool *database.Pool
}

// NewRepository creates a new items repository.
func NewRepository(pool *database.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create inserts a new item.
//
// The nullable columns are passed as the domain pointers: the generated code maps
// a nil pointer to SQL NULL, so there is nothing to translate.
func (r *Repository) Create(ctx context.Context, exec database.Executor, item Item) (Item, error) {
	q := sqlc.NewFromExecutor(exec)

	i, err := q.CreateItem(ctx, sqlc.CreateItemParams{
		ID:               item.ID,
		UserID:           item.UserID,
		CategoryID:       item.CategoryID,
		Name:             item.Name,
		Brand:            item.Brand,
		Description:      item.Description,
		PurchaseYear:     item.PurchaseYear,
		PurchasePrice:    item.PurchasePrice,
		PriceCurrency:    item.PriceCurrency,
		PurchasePlace:    item.PurchasePlace,
		ConditionRating:  item.ConditionRating,
		PreferenceRating: item.PreferenceRating,
		LastWornOn:       item.LastWornOn,
		StorageLocation:  item.StorageLocation,
		Season:           item.Season,
		Color:            item.Color,
		Size:             item.Size,
		Status:           item.Status,
		Version:          item.Version,
	})
	if err != nil {
		return item, fmt.Errorf("create item: %w", err)
	}

	return toItem(i), nil
}

// GetByID returns an item by ID with ownership check.
func (r *Repository) GetByID(ctx context.Context, exec database.Executor, id, userID uuid.UUID) (Item, error) {
	q := sqlc.NewFromExecutor(exec)

	row, err := q.GetItem(ctx, sqlc.GetItemParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return Item{}, fmt.Errorf("get item: %w", err)
	}

	return toItemWithCategory(row), nil
}

// Update updates an item with version check.
//
// userID is a separate parameter rather than a field of the patch: the owner of
// the row is never taken from the payload being written, and the patch carries
// only the entity id. Passing patch.ID here made every UPDATE match zero rows.
//
// A nil pointer in the patch means "absent" and reaches the database as NULL,
// which is what the COALESCE in UpdateItem reads as "keep the stored value".
func (r *Repository) Update(ctx context.Context, exec database.Executor, userID uuid.UUID, patch ItemPatch) (Item, error) {
	q := sqlc.NewFromExecutor(exec)

	i, err := q.UpdateItem(ctx, sqlc.UpdateItemParams{
		ID:               patch.ID,
		UserID:           userID,
		CategoryID:       patch.CategoryID,
		Name:             patch.Name,
		Brand:            patch.Brand,
		Description:      patch.Description,
		PurchaseYear:     patch.PurchaseYear,
		PurchasePrice:    patch.PurchasePrice,
		PriceCurrency:    patch.PriceCurrency,
		PurchasePlace:    patch.PurchasePlace,
		ConditionRating:  patch.ConditionRating,
		PreferenceRating: patch.PreferenceRating,
		LastWornOn:       patch.LastWornOn,
		StorageLocation:  patch.StorageLocation,
		Season:           patch.Season,
		Color:            patch.Color,
		Size:             patch.Size,
		Status:           patch.Status,
		Version:          patch.BaseVersion,
	})
	if err != nil {
		return Item{}, fmt.Errorf("update item: %w", err)
	}

	return toItem(i), nil
}

// SoftDelete marks an item as deleted.
func (r *Repository) SoftDelete(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) error {
	q := sqlc.NewFromExecutor(exec)

	_, err := q.SoftDeleteItem(ctx, sqlc.SoftDeleteItemParams{
		ID:      id,
		UserID:  userID,
		Version: version,
	})
	if err != nil {
		return fmt.Errorf("soft delete item: %w", err)
	}

	return nil
}

// Archive marks an item as archived.
func (r *Repository) Archive(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) (Item, error) {
	q := sqlc.NewFromExecutor(exec)

	i, err := q.ArchiveItem(ctx, sqlc.ArchiveItemParams{
		ID:      id,
		UserID:  userID,
		Version: version,
	})
	if err != nil {
		return Item{}, fmt.Errorf("archive item: %w", err)
	}

	return toItem(i), nil
}

// Unarchive removes the archive flag from an item.
func (r *Repository) Unarchive(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) (Item, error) {
	q := sqlc.NewFromExecutor(exec)

	i, err := q.UnarchiveItem(ctx, sqlc.UnarchiveItemParams{
		ID:      id,
		UserID:  userID,
		Version: version,
	})
	if err != nil {
		return Item{}, fmt.Errorf("unarchive item: %w", err)
	}

	return toItem(i), nil
}

// List returns items matching the options with filtering, sorting and pagination.
func (r *Repository) List(ctx context.Context, exec database.Executor, opts ListOptions) ([]Item, error) {
	q := sqlc.NewFromExecutor(exec)

	var cursorUpdatedAt *time.Time
	var cursorID *uuid.UUID
	if opts.Cursor != nil {
		cursorUpdatedAt = &opts.Cursor.UpdatedAt
		cursorID = &opts.Cursor.ID
	}

	items, err := q.ListItems(ctx, sqlc.ListItemsParams{
		UserID:          opts.UserID,
		IncludeArchived: opts.Archived,
		CategoryID:      opts.CategoryID,
		Query:           likePattern(opts.Query),
		Status:          opts.Status,
		Season:          opts.Season,
		Condition:       opts.Condition,
		CursorUpdatedAt: cursorUpdatedAt,
		CursorID:        cursorID,
		PageLimit:       opts.Limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}

	result := make([]Item, len(items))
	for i, item := range items {
		result[i] = toItem(item)
	}

	return result, nil
}

// CountItems returns the count of items matching the options.
func (r *Repository) CountItems(ctx context.Context, exec database.Executor, opts ListOptions) (int64, error) {
	q := sqlc.NewFromExecutor(exec)

	count, err := q.CountItems(ctx, sqlc.CountItemsParams{
		UserID:          opts.UserID,
		IncludeArchived: opts.Archived,
		CategoryID:      opts.CategoryID,
		Query:           likePattern(opts.Query),
		Status:          opts.Status,
	})
	if err != nil {
		return 0, fmt.Errorf("count items: %w", err)
	}

	return count, nil
}

// ListStorageLocationSuggestions returns distinct storage locations matching the query.
func (r *Repository) ListStorageLocationSuggestions(ctx context.Context, exec database.Executor, userID uuid.UUID, query string, limit int32) ([]string, error) {
	q := sqlc.NewFromExecutor(exec)

	rows, err := q.ListStorageLocationSuggestions(ctx, sqlc.ListStorageLocationSuggestionsParams{
		UserID:    userID,
		Search:    &query,
		PageLimit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list storage location suggestions: %w", err)
	}

	// storage_location is filtered to NOT NULL by the query, but the column itself
	// is nullable, so the generated type cannot promise a value. Anything empty is
	// skipped rather than turned into a blank suggestion.
	result := make([]string, 0, len(rows))
	for _, loc := range rows {
		if loc == nil || *loc == "" {
			continue
		}
		result = append(result, *loc)
	}

	return result, nil
}

// likePattern wraps a search term for the LIKE matches in the list queries. A nil
// filter stays nil: SQL NULL is how "no filter on this column" is expressed.
func likePattern(s *string) *string {
	if s == nil {
		return nil
	}
	pattern := "%" + *s + "%"
	return &pattern
}

// toItem converts sqlc.Item to domain Item. The generated model already uses
// pointers for nullable columns, which is what the domain type stores.
func toItem(i sqlc.Item) Item {
	return Item{
		ID:               i.ID,
		UserID:           i.UserID,
		CategoryID:       i.CategoryID,
		Name:             i.Name,
		Brand:            i.Brand,
		Description:      i.Description,
		PurchaseYear:     i.PurchaseYear,
		PurchasePrice:    i.PurchasePrice,
		PriceCurrency:    i.PriceCurrency,
		PurchasePlace:    i.PurchasePlace,
		ConditionRating:  i.ConditionRating,
		PreferenceRating: i.PreferenceRating,
		LastWornOn:       i.LastWornOn,
		StorageLocation:  i.StorageLocation,
		Season:           i.Season,
		Color:            i.Color,
		Size:             i.Size,
		Status:           i.Status,
		Version:          i.Version,
		ArchivedAt:       i.ArchivedAt,
		DeletedAt:        i.DeletedAt,
		CreatedAt:        i.CreatedAt,
		UpdatedAt:        i.UpdatedAt,
	}
}

// toItemWithCategory converts a sqlc.GetItemRow (which includes category_name
// from the LEFT JOIN in GetItem) to a domain Item.
func toItemWithCategory(r sqlc.GetItemRow) Item {
	it := toItem(sqlc.Item{
		ID:               r.ID,
		UserID:           r.UserID,
		CategoryID:       r.CategoryID,
		Name:             r.Name,
		Brand:            r.Brand,
		Description:      r.Description,
		PurchaseYear:     r.PurchaseYear,
		PurchasePrice:    r.PurchasePrice,
		PriceCurrency:    r.PriceCurrency,
		PurchasePlace:    r.PurchasePlace,
		ConditionRating:  r.ConditionRating,
		PreferenceRating: r.PreferenceRating,
		LastWornOn:       r.LastWornOn,
		StorageLocation:  r.StorageLocation,
		Season:           r.Season,
		Color:            r.Color,
		Size:             r.Size,
		Status:           r.Status,
		Version:          r.Version,
		ArchivedAt:       r.ArchivedAt,
		DeletedAt:        r.DeletedAt,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	})
	it.CategoryName = r.CategoryName
	return it
}
