package sqlc

import (
	"context"
)

// Hand-written implementations of the queries defined in sql/queries/items.sql.
// They replace the ErrNotFound placeholders that used to live in models.go:
// every item read or write used to fail before reaching the database.
// See queries_identity.go for the contract notes (a missing row is reported as
// the bare ErrNotFound sentinel, so the domain layer can turn it into
// ErrItemNotFound / ErrVersionConflict with errors.Is).

const itemColumns = `id, user_id, category_id, name, brand, description, purchase_year, purchase_price, price_currency, purchase_place, condition_rating, preference_rating, last_worn_on, storage_location, season, color, size, status, version, archived_at, deleted_at, created_at, updated_at`

const createItemSQL = `-- name: CreateItem :one
INSERT INTO items (
    id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16, $17, $18, $19
)
RETURNING ` + itemColumns

func (q *Queries) CreateItem(ctx context.Context, arg CreateItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, createItemSQL,
		arg.ID,
		arg.UserID,
		arg.CategoryID,
		arg.Name,
		arg.Brand,
		arg.Description,
		arg.PurchaseYear,
		arg.PurchasePrice,
		arg.PriceCurrency,
		arg.PurchasePlace,
		arg.ConditionRating,
		arg.PreferenceRating,
		arg.LastWornOn,
		arg.StorageLocation,
		arg.Season,
		arg.Color,
		arg.Size,
		arg.Status,
		arg.Version,
	)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getItemSQL = `-- name: GetItem :one
SELECT ` + itemColumns + ` FROM items
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1`

func (q *Queries) GetItem(ctx context.Context, arg GetItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, getItemSQL, arg.ID, arg.UserID)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// updateItemSQL patches every column through COALESCE: an absent field keeps the
// stored value. The earlier version assigned brand/description/... directly, so
// a partial PATCH nulled out every field the client did not send — silent data
// loss on the first successful update.
//
// The flip side is known and scheduled for PR 4 (null semantics): COALESCE cannot
// clear a nullable column, so "remove the season" is not expressible yet.
const updateItemSQL = `-- name: UpdateItem :one
UPDATE items
SET
    category_id = COALESCE($3, category_id),
    name = COALESCE($4, name),
    brand = COALESCE($5, brand),
    description = COALESCE($6, description),
    purchase_year = COALESCE($7, purchase_year),
    purchase_price = COALESCE($8, purchase_price),
    price_currency = COALESCE($9, price_currency),
    purchase_place = COALESCE($10, purchase_place),
    condition_rating = COALESCE($11, condition_rating),
    preference_rating = COALESCE($12, preference_rating),
    last_worn_on = COALESCE($13, last_worn_on),
    storage_location = COALESCE($14, storage_location),
    season = COALESCE($15, season),
    color = COALESCE($16, color),
    size = COALESCE($17, size),
    status = COALESCE($18, status),
    version = version + 1,
    updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $19
RETURNING ` + itemColumns

func (q *Queries) UpdateItem(ctx context.Context, arg UpdateItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, updateItemSQL,
		arg.ID,
		arg.UserID,
		arg.CategoryID,
		arg.Name,
		arg.Brand,
		arg.Description,
		arg.PurchaseYear,
		arg.PurchasePrice,
		arg.PriceCurrency,
		arg.PurchasePlace,
		arg.ConditionRating,
		arg.PreferenceRating,
		arg.LastWornOn,
		arg.StorageLocation,
		arg.Season,
		arg.Color,
		arg.Size,
		arg.Status,
		arg.Version,
	)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const softDeleteItemSQL = `-- name: SoftDeleteItem :one
UPDATE items
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING ` + itemColumns

func (q *Queries) SoftDeleteItem(ctx context.Context, arg SoftDeleteItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, softDeleteItemSQL, arg.ID, arg.UserID, arg.Version)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const archiveItemSQL = `-- name: ArchiveItem :one
UPDATE items
SET archived_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING ` + itemColumns

func (q *Queries) ArchiveItem(ctx context.Context, arg ArchiveItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, archiveItemSQL, arg.ID, arg.UserID, arg.Version)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const unarchiveItemSQL = `-- name: UnarchiveItem :one
UPDATE items
SET archived_at = NULL, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING ` + itemColumns

func (q *Queries) UnarchiveItem(ctx context.Context, arg UnarchiveItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, unarchiveItemSQL, arg.ID, arg.UserID, arg.Version)

	i, err := scanItem(row)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// listItemsSQL filters by the exact category, the way CountItems already does.
// The previous formulation
//
//	category_id = $2 OR category_id IN (SELECT id FROM categories WHERE user_id = $1 ...)
//
// was always true for a row owned by $1, so the category filter silently matched
// everything. Filtering by a category together with its descendants needs a
// recursive CTE and is tracked separately.
const listItemsSQL = `-- name: ListItems :many
SELECT ` + itemColumns + ` FROM items
WHERE user_id = $1
  AND deleted_at IS NULL
  AND ($7::boolean IS FALSE OR archived_at IS NULL)
  AND ($2::uuid IS NULL OR category_id = $2)
  AND ($3::text IS NULL OR
       LOWER(name) LIKE LOWER($3) OR
       LOWER(brand) LIKE LOWER($3) OR
       LOWER(description) LIKE LOWER($3))
  AND ($4::text IS NULL OR status = $4)
  AND ($5::text IS NULL OR season = $5)
  AND ($6::smallint IS NULL OR condition_rating = $6)
ORDER BY updated_at DESC, id DESC
LIMIT $8 OFFSET $9`

func (q *Queries) ListItems(ctx context.Context, arg ListItemsParams) ([]Item, error) {
	rows, err := q.db.QueryContext(ctx, listItemsSQL,
		arg.UserID,
		arg.CategoryID,
		arg.Query,
		arg.Status,
		arg.Season,
		arg.Condition,
		arg.Archived,
		arg.Limit,
		arg.Offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []Item
	for rows.Next() {
		i, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const countItemsSQL = `-- name: CountItems :one
SELECT COUNT(*) FROM items
WHERE user_id = $1
  AND deleted_at IS NULL
  AND ($5::boolean IS FALSE OR archived_at IS NULL)
  AND ($2::uuid IS NULL OR category_id = $2)
  AND ($3::text IS NULL OR
       LOWER(name) LIKE LOWER($3) OR
       LOWER(brand) LIKE LOWER($3) OR
       LOWER(description) LIKE LOWER($3))
  AND ($4::text IS NULL OR status = $4)`

func (q *Queries) CountItems(ctx context.Context, arg CountItemsParams) (int64, error) {
	var count int64
	err := q.db.QueryRowContext(ctx, countItemsSQL,
		arg.UserID,
		arg.CategoryID,
		arg.Query,
		arg.Status,
		arg.Archived,
	).Scan(&count)
	if err != nil {
		return 0, notFoundIfNoRows(err)
	}
	return count, nil
}

const listStorageLocationSuggestionsSQL = `-- name: ListStorageLocationSuggestions :many
SELECT DISTINCT storage_location
FROM items
WHERE user_id = $1
  AND storage_location IS NOT NULL
  AND deleted_at IS NULL
  AND LOWER(storage_location) LIKE LOWER('%' || $2 || '%')
ORDER BY storage_location
LIMIT $3`

func (q *Queries) ListStorageLocationSuggestions(ctx context.Context, arg ListStorageLocationSuggestionsParams) ([]string, error) {
	rows, err := q.db.QueryContext(ctx, listStorageLocationSuggestionsSQL, arg.UserID, arg.Query, arg.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var suggestions []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		suggestions = append(suggestions, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return suggestions, nil
}

func scanItem(row scannable) (Item, error) {
	var i Item
	err := row.Scan(
		&i.ID,
		&i.UserID,
		&i.CategoryID,
		&i.Name,
		&i.Brand,
		&i.Description,
		&i.PurchaseYear,
		&i.PurchasePrice,
		&i.PriceCurrency,
		&i.PurchasePlace,
		&i.ConditionRating,
		&i.PreferenceRating,
		&i.LastWornOn,
		&i.StorageLocation,
		&i.Season,
		&i.Color,
		&i.Size,
		&i.Status,
		&i.Version,
		&i.ArchivedAt,
		&i.DeletedAt,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	return i, err
}
