package sqlc

import (
	"context"
)

// Hand-written implementations of the queries defined in sql/queries/photos.sql.
// They replace the ErrNotFound placeholders that used to live in models.go.
// content_hash is inserted and patched here as well: the upload pipeline computes
// it, and without the column in the statement the value only ever appeared in the
// journal payload, never in the row.

const photoColumns = `id, item_id, user_id, sort_order, status, object_key, thumbnail_key, mime_type, size_bytes, width, height, content_hash, processing_error, version, deleted_at, created_at, updated_at`

const createPhotoSQL = `-- name: CreatePhoto :one
INSERT INTO item_photos (
    id, item_id, user_id, sort_order, status, object_key, thumbnail_key,
    mime_type, size_bytes, width, height, content_hash, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING ` + photoColumns

func (q *Queries) CreatePhoto(ctx context.Context, arg CreatePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, createPhotoSQL,
		arg.ID,
		arg.ItemID,
		arg.UserID,
		arg.SortOrder,
		arg.Status,
		arg.ObjectKey,
		arg.ThumbnailKey,
		arg.MimeType,
		arg.SizeBytes,
		arg.Width,
		arg.Height,
		arg.ContentHash,
		arg.Version,
	)

	p, err := scanPhoto(row)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const getPhotoSQL = `-- name: GetPhoto :one
SELECT ` + photoColumns + ` FROM item_photos
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1`

func (q *Queries) GetPhoto(ctx context.Context, arg GetPhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, getPhotoSQL, arg.ID, arg.UserID)

	p, err := scanPhoto(row)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const getPhotoByItemSQL = `-- name: GetPhotoByItem :many
SELECT ` + photoColumns + ` FROM item_photos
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
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		photos = append(photos, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return photos, nil
}

// updatePhotoSQL keeps every absent column through COALESCE, like UpdateItem.
// processing_error is patchable because marking a photo failed is the only way to
// report the reason to the client, and status alone does not carry it.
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
    content_hash = COALESCE($10, content_hash),
    processing_error = COALESCE($11, processing_error),
    version = version + 1,
    updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $12
RETURNING ` + photoColumns

func (q *Queries) UpdatePhoto(ctx context.Context, arg UpdatePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, updatePhotoSQL,
		arg.ID,
		arg.UserID,
		arg.Status,
		arg.ObjectKey,
		arg.ThumbnailKey,
		arg.MimeType,
		arg.SizeBytes,
		arg.Width,
		arg.Height,
		arg.ContentHash,
		arg.ProcessingError,
		arg.Version,
	)

	p, err := scanPhoto(row)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const softDeletePhotoSQL = `-- name: SoftDeletePhoto :one
UPDATE item_photos
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING ` + photoColumns

func (q *Queries) SoftDeletePhoto(ctx context.Context, arg SoftDeletePhotoParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, softDeletePhotoSQL, arg.ID, arg.UserID, arg.Version)

	p, err := scanPhoto(row)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

const updatePhotoSortOrderSQL = `-- name: UpdatePhotoSortOrder :one
UPDATE item_photos
SET sort_order = $3, version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $4
RETURNING ` + photoColumns

func (q *Queries) UpdatePhotoSortOrder(ctx context.Context, arg UpdatePhotoSortOrderParams) (Photo, error) {
	row := q.db.QueryRowContext(ctx, updatePhotoSortOrderSQL, arg.ID, arg.UserID, arg.SortOrder, arg.Version)

	p, err := scanPhoto(row)
	if err != nil {
		return Photo{}, notFoundIfNoRows(err)
	}
	return p, nil
}

func scanPhoto(row scannable) (Photo, error) {
	var p Photo
	err := row.Scan(
		&p.ID,
		&p.ItemID,
		&p.UserID,
		&p.SortOrder,
		&p.Status,
		&p.ObjectKey,
		&p.ThumbnailKey,
		&p.MimeType,
		&p.SizeBytes,
		&p.Width,
		&p.Height,
		&p.ContentHash,
		&p.ProcessingError,
		&p.Version,
		&p.DeletedAt,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
	return p, err
}
