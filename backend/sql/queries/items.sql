-- name: CreateItem :one
INSERT INTO items (
    id, user_id, category_id, name, brand, description,
    purchase_year, purchase_price, price_currency, purchase_place,
    condition_rating, preference_rating, last_worn_on,
    storage_location, season, color, size, status, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16, $17, $18, $19
)
RETURNING *;

-- name: GetItem :one
SELECT i.*, c.name AS category_name
FROM items i
LEFT JOIN categories c
  ON c.id = i.category_id AND c.user_id = i.user_id AND c.deleted_at IS NULL
WHERE i.id = $1 AND i.user_id = $2 AND i.deleted_at IS NULL
LIMIT 1;

-- name: UpdateItem :one
-- Every column goes through COALESCE so that an absent field keeps the stored
-- value. The previous version assigned brand/description/... directly, which
-- nulled out every field a partial PATCH did not send.
-- sqlc.narg marks a parameter nullable, so the generated Go field stays a pointer
-- even for a NOT NULL column: nil is how the caller says "absent", and a plain
-- string could never carry that.
UPDATE items
SET
    category_id = COALESCE(sqlc.narg(category_id), category_id),
    name = COALESCE(sqlc.narg(name), name),
    brand = COALESCE(sqlc.narg(brand), brand),
    description = COALESCE(sqlc.narg(description), description),
    purchase_year = COALESCE(sqlc.narg(purchase_year), purchase_year),
    purchase_price = COALESCE(sqlc.narg(purchase_price), purchase_price),
    price_currency = COALESCE(sqlc.narg(price_currency), price_currency),
    purchase_place = COALESCE(sqlc.narg(purchase_place), purchase_place),
    condition_rating = COALESCE(sqlc.narg(condition_rating), condition_rating),
    preference_rating = COALESCE(sqlc.narg(preference_rating), preference_rating),
    last_worn_on = COALESCE(sqlc.narg(last_worn_on), last_worn_on),
    storage_location = COALESCE(sqlc.narg(storage_location), storage_location),
    season = COALESCE(sqlc.narg(season), season),
    color = COALESCE(sqlc.narg(color), color),
    size = COALESCE(sqlc.narg(size), size),
    status = COALESCE(sqlc.narg(status), status),
    version = version + 1,
    updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND version = sqlc.arg(version)
RETURNING *;

-- name: SoftDeleteItem :one
UPDATE items
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING *;

-- name: ArchiveItem :one
UPDATE items
SET archived_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING *;

-- name: UnarchiveItem :one
UPDATE items
SET archived_at = NULL, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING *;

-- name: ListItems :many
-- Every filter except the user and the archive switch is optional and reaches the
-- database as SQL NULL; sqlc.narg is what keeps those parameters nullable.
-- Cursor pagination: when cursor_updated_at and cursor_id are both non-null,
-- the query uses (updated_at, id) < (cursor_updated_at, cursor_id) for DESC
-- ordering, replacing OFFSET-based pagination.
SELECT * FROM items
WHERE user_id = sqlc.arg(user_id)
  AND deleted_at IS NULL
  AND (sqlc.arg(include_archived)::boolean IS FALSE OR archived_at IS NULL)
  AND (sqlc.narg(category_id)::uuid IS NULL OR category_id = sqlc.narg(category_id))
  AND (sqlc.narg(query)::text IS NULL OR
       LOWER(name) LIKE LOWER(sqlc.narg(query)) OR
       LOWER(brand) LIKE LOWER(sqlc.narg(query)) OR
       LOWER(description) LIKE LOWER(sqlc.narg(query)))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(season)::text IS NULL OR season = sqlc.narg(season))
  AND (sqlc.narg(condition)::smallint IS NULL OR condition_rating = sqlc.narg(condition))
   AND (sqlc.narg(cursor_updated_at)::timestamptz IS NULL
        OR sqlc.narg(cursor_id)::uuid IS NULL
        OR (updated_at, id) < (sqlc.narg(cursor_updated_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY updated_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::integer;

-- name: CountItems :one
-- Same optional filters as ListItems, without the ones that only reorder or
-- paginate the result.
SELECT COUNT(*) FROM items
WHERE user_id = sqlc.arg(user_id)
  AND deleted_at IS NULL
  AND (sqlc.arg(include_archived)::boolean IS FALSE OR archived_at IS NULL)
  AND (sqlc.narg(category_id)::uuid IS NULL OR category_id = sqlc.narg(category_id))
  AND (sqlc.narg(query)::text IS NULL OR
       LOWER(name) LIKE LOWER(sqlc.narg(query)) OR
       LOWER(brand) LIKE LOWER(sqlc.narg(query)) OR
       LOWER(description) LIKE LOWER(sqlc.narg(query)))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status));

-- name: ListStorageLocationSuggestions :many
SELECT DISTINCT storage_location
FROM items
WHERE user_id = sqlc.arg(user_id)
  AND storage_location IS NOT NULL
  AND deleted_at IS NULL
  AND LOWER(storage_location) LIKE LOWER('%' || sqlc.arg(search) || '%')
ORDER BY storage_location
LIMIT sqlc.arg(page_limit)::integer;
