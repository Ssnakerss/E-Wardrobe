package sqlc

import (
	"context"
)

// Hand-written implementations of the queries defined in
// sql/queries/items.sql. They mirror what `sqlc generate` would produce for
// the pgx/v5 driver, so the sqlc.yaml wiring can replace them later without
// touching call sites.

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
RETURNING id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at`

func (q *Queries) CreateItem(ctx context.Context, arg CreateItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, createItemSQL,
		arg.ID, arg.UserID, arg.CategoryID, arg.Name,
		arg.Brand, arg.Description, arg.PurchaseYear,
		arg.PurchasePrice, arg.PriceCurrency, arg.PurchasePlace,
		arg.ConditionRating, arg.PreferenceRating, arg.LastWornOn,
		arg.StorageLocation, arg.Season, arg.Color, arg.Size,
		arg.Status, arg.Version,
	)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, err
	}
	return i, nil
}

const getItemSQL = `-- name: GetItem :one
SELECT id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at
FROM items
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1`

func (q *Queries) GetItem(ctx context.Context, arg GetItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, getItemSQL, arg.ID, arg.UserID)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const updateItemSQL = `-- name: UpdateItem :one
UPDATE items
SET
    category_id = COALESCE($3, category_id),
    name = COALESCE($4, name),
    brand = $5,
    description = $6,
    purchase_year = $7,
    purchase_price = $8,
    price_currency = $9,
    purchase_place = $10,
    condition_rating = $11,
    preference_rating = $12,
    last_worn_on = $13,
    storage_location = $14,
    season = $15,
    color = $16,
    size = $17,
    status = COALESCE($18, status),
    version = version + 1,
    updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $19
RETURNING id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at`

func (q *Queries) UpdateItem(ctx context.Context, arg UpdateItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, updateItemSQL,
		arg.ID, arg.UserID,
		arg.CategoryID,
		arg.Name, arg.Brand, arg.Description,
		arg.PurchaseYear, arg.PurchasePrice, arg.PriceCurrency,
		arg.PurchasePlace,
		arg.ConditionRating, arg.PreferenceRating, arg.LastWornOn,
		arg.StorageLocation, arg.Season, arg.Color, arg.Size,
		arg.Status, arg.Version,
	)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const softDeleteItemSQL = `-- name: SoftDeleteItem :one
UPDATE items
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at`

func (q *Queries) SoftDeleteItem(ctx context.Context, arg SoftDeleteItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, softDeleteItemSQL, arg.ID, arg.UserID, arg.Version)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const archiveItemSQL = `-- name: ArchiveItem :one
UPDATE items
SET archived_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at`

func (q *Queries) ArchiveItem(ctx context.Context, arg ArchiveItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, archiveItemSQL, arg.ID, arg.UserID, arg.Version)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const unarchiveItemSQL = `-- name: UnarchiveItem :one
UPDATE items
SET archived_at = NULL, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at`

func (q *Queries) UnarchiveItem(ctx context.Context, arg UnarchiveItemParams) (Item, error) {
	row := q.db.QueryRowContext(ctx, unarchiveItemSQL, arg.ID, arg.UserID, arg.Version)

	var i Item
	err := scanItem(row, &i)
	if err != nil {
		return Item{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const listItemsSQL = `-- name: ListItems :many
SELECT id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status,
    version, archived_at, deleted_at, created_at, updated_at
FROM items
WHERE user_id = $1
  AND deleted_at IS NULL
  AND ($7::boolean IS FALSE OR archived_at IS NULL)
  AND ($2::uuid IS NULL OR category_id = $2 OR category_id IN (
      SELECT id FROM categories WHERE user_id = $1 AND deleted_at IS NULL
  ))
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
		arg.UserID, arg.CategoryID,
		arg.Query, arg.Status, arg.Season, arg.Condition,
		arg.Archived, arg.Limit, arg.Offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []Item
	for rows.Next() {
		var i Item
		if err := scanItem(rows, &i); err != nil {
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
		arg.UserID, arg.CategoryID,
		arg.Query, arg.Status, arg.Archived,
	).Scan(&count)
	if err != nil {
		return 0, err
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
	rows, err := q.db.QueryContext(ctx, listStorageLocationSuggestionsSQL,
		arg.UserID, arg.Query, arg.Limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var locations []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, err
		}
		locations = append(locations, loc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return locations, nil
}

// scanItem scans a row into an Item struct.
func scanItem(row scannable, dest *Item) error {
	return row.Scan(
		&dest.ID,
		&dest.UserID,
		&dest.CategoryID,
		&dest.Name,
		&dest.Brand,
		&dest.Description,
		&dest.PurchaseYear,
		&dest.PurchasePrice,
		&dest.PriceCurrency,
		&dest.PurchasePlace,
		&dest.ConditionRating,
		&dest.PreferenceRating,
		&dest.LastWornOn,
		&dest.StorageLocation,
		&dest.Season,
		&dest.Color,
		&dest.Size,
		&dest.Status,
		&dest.Version,
		&dest.ArchivedAt,
		&dest.DeletedAt,
		&dest.CreatedAt,
		&dest.UpdatedAt,
	)
}
