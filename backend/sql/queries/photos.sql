-- name: CreatePhoto :one
INSERT INTO item_photos (
    id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: GetPhoto :one
SELECT * FROM item_photos
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1;

-- name: GetPhotoByItem :many
SELECT * FROM item_photos
WHERE item_id = $1 AND user_id = $2 AND deleted_at IS NULL
ORDER BY sort_order, created_at;

-- name: GetPhotosByItems :many
SELECT * FROM item_photos
WHERE item_id = ANY($1::uuid[])
  AND user_id = $2
  AND deleted_at IS NULL
ORDER BY item_id, sort_order, created_at;

-- name: UpdatePhoto :one
-- COALESCE keeps the stored value when the patch omits a field, and sqlc.narg is
-- what lets an absent field reach the database as NULL even for status, which is
-- a NOT NULL column: the pointer says "absent", the value says "write this".
UPDATE item_photos
SET
    status = COALESCE(sqlc.narg(status), status),
    object_key = COALESCE(sqlc.narg(object_key), object_key),
    thumbnail_key = COALESCE(sqlc.narg(thumbnail_key), thumbnail_key),
    mime_type = COALESCE(sqlc.narg(mime_type), mime_type),
    size_bytes = COALESCE(sqlc.narg(size_bytes), size_bytes),
    width = COALESCE(sqlc.narg(width), width),
    height = COALESCE(sqlc.narg(height), height),
    content_hash = COALESCE(sqlc.narg(content_hash), content_hash),
    processing_error = COALESCE(sqlc.narg(processing_error), processing_error),
    version = version + 1,
    updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND version = sqlc.arg(version)
RETURNING *;

-- name: SoftDeletePhoto :one
UPDATE item_photos
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING *;

-- name: UpdatePhotoSortOrder :one
UPDATE item_photos
SET sort_order = $3, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $4
RETURNING *;
