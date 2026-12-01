package sqlc

import (
	"context"
)

// Hand-written implementations of the queries defined in
// sql/queries/photos.sql. They mirror what `sqlc generate` would produce for
// the pgx/v5 driver.

const createPhotoSQL = `-- name: CreatePhoto :one
INSERT INTO item_photos (
    id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at`

func (q *Queries) CreatePhoto(ctx context.Context, arg CreatePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, createPhotoSQL,
		arg.ID, arg.ItemID, arg.UserID, arg.SortOrder, arg.Status,
		arg.ObjectKey, arg.ThumbnailKey,
		arg.MimeType, arg.SizeBytes, arg.Width, arg.Height,
		arg.Version,
	)

	var p Photo
	err := scanPhoto(row, &p)
	if err != nil {
		return Photo{}, err
	}
	return p, nil
}

const getPhotoSQL = `-- name: GetPhoto :one
SELECT id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at
FROM item_photos
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1`

func (q *Queries) GetPhoto(ctx context.Context, arg GetPhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, getPhotoSQL, arg.ID, arg.UserID)

	var p Photo
	err := scanPhoto(row, &p)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const getPhotoByItemSQL = `-- name: GetPhotoByItem :many
SELECT id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at
FROM item_photos
WHERE item_id = $1 AND user_id = $2 AND deleted_at IS NULL
ORDER BY sort_order, created_at`

func (q *Queries) GetPhotoByItem(ctx context.Context, arg GetPhotoByItemParams) ([]Photo, error) {
	rows, err := q.db.QueryContext(ctx, getPhotoByItemSQL, arg.ItemID, arg.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var photos []Photo
	for rows.Next() {
		var p Photo
		if err := scanPhoto(rows, &p); err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return photos, nil
}

const updatePhotoSQL = `-- name: UpdatePhoto :one
UPDATE item_photos
SET
    status = COALESCE($3, status),
    object_key = COALESCE($4, object_key),
    thumbnail_key = COALESCE($5, thumbnail_key),
    mime_type = COALESCE($6, mime_type),
    size_bytes = COALESCE($7, size_bytes),
    width = COALESCE($8, width),
    height = COALESCE($9, height),
    version = version + 1,
    updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $10
RETURNING id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at`

func (q *Queries) UpdatePhoto(ctx context.Context, arg UpdatePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, updatePhotoSQL,
		arg.ID, arg.UserID,
		arg.Status, arg.ObjectKey, arg.ThumbnailKey,
		arg.MimeType, arg.SizeBytes, arg.Width, arg.Height,
		arg.Version,
	)

	var p Photo
	err := scanPhoto(row, &p)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const softDeletePhotoSQL = `-- name: SoftDeletePhoto :one
UPDATE item_photos
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at`

func (q *Queries) SoftDeletePhoto(ctx context.Context, arg SoftDeletePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, softDeletePhotoSQL, arg.ID, arg.UserID, arg.Version)

	var p Photo
	err := scanPhoto(row, &p)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const updatePhotoSortOrderSQL = `-- name: UpdatePhotoSortOrder :one
UPDATE item_photos
SET sort_order = $3, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $4
RETURNING id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, processing_error,
    version, deleted_at, created_at, updated_at`

func (q *Queries) UpdatePhotoSortOrder(ctx context.Context, arg UpdatePhotoSortOrderParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, updatePhotoSortOrderSQL,
		arg.ID, arg.UserID, arg.SortOrder, arg.Version,
	)

	var p Photo
	err := scanPhoto(row, &p)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

// scanPhoto scans a row into a Photo struct.
func scanPhoto(row scannable, dest *Photo) error {
	return row.Scan(
		&dest.ID,
		&dest.ItemID,
		&dest.UserID,
		&dest.SortOrder,
		&dest.Status,
		&dest.ObjectKey,
		&dest.ThumbnailKey,
		&dest.MimeType,
		&dest.SizeBytes,
		&dest.Width,
		&dest.Height,
		&dest.ContentHash,
		&dest.ProcessingError,
		&dest.Version,
		&dest.DeletedAt,
		&dest.CreatedAt,
		&dest.UpdatedAt,
	)
}
