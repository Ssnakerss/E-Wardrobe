package sqlc

import (
	"context"

	"github.com/google/uuid"
)

// Hand-written implementations of the queries defined in
// sql/queries/categories.sql. See queries_identity.go for the contract notes
// (no-row results are reported as the bare ErrNotFound sentinel).

const categoryColumns = `id, user_id, parent_id, template_key, name, sort_order, version, archived_at, deleted_at, created_at, updated_at`

const upsertCategorySQL = `-- name: UpsertCategory :one
INSERT INTO categories (
    id, user_id, parent_id, template_key, name, sort_order, version
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
ON CONFLICT (id) DO UPDATE
SET
    parent_id = EXCLUDED.parent_id,
    template_key = EXCLUDED.template_key,
    name = EXCLUDED.name,
    sort_order = EXCLUDED.sort_order,
    version = EXCLUDED.version,
    updated_at = now()
RETURNING ` + categoryColumns

func (q *Queries) UpsertCategory(ctx context.Context, arg UpsertCategoryParams) (Category, error) {
	row := q.db.QueryRowContext(ctx, upsertCategorySQL,
		arg.ID, arg.UserID, arg.ParentID, arg.TemplateKey, arg.Name, arg.SortOrder, arg.Version,
	)

	i, err := scanCategory(row)
	if err != nil {
		return Category{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getCategorySQL = `-- name: GetCategory :one
SELECT ` + categoryColumns + ` FROM categories
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1`

func (q *Queries) GetCategory(ctx context.Context, arg GetCategoryParams) (Category, error) {
	row := q.db.QueryRowContext(ctx, getCategorySQL, arg.ID, arg.UserID)

	i, err := scanCategory(row)
	if err != nil {
		return Category{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const listCategoriesSQL = `-- name: ListCategories :many
SELECT ` + categoryColumns + ` FROM categories
WHERE user_id = $1 AND deleted_at IS NULL
ORDER BY sort_order, name`

func (q *Queries) ListCategories(ctx context.Context, userID uuid.UUID) ([]Category, error) {
	rows, err := q.db.QueryContext(ctx, listCategoriesSQL, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []Category
	for rows.Next() {
		i, err := scanCategory(rows)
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

const updateCategorySQL = `-- name: UpdateCategory :one
UPDATE categories
SET
    parent_id = COALESCE($3, parent_id),
    template_key = COALESCE($4, template_key),
    name = COALESCE($5, name),
    sort_order = COALESCE($6, sort_order),
    version = version + 1,
    updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $7
RETURNING ` + categoryColumns

func (q *Queries) UpdateCategory(ctx context.Context, arg UpdateCategoryParams) (Category, error) {
	row := q.db.QueryRowContext(ctx, updateCategorySQL,
		arg.ID, arg.UserID, arg.ParentID, arg.TemplateKey, arg.Name, arg.SortOrder, arg.Version,
	)

	i, err := scanCategory(row)
	if err != nil {
		return Category{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const softDeleteCategorySQL = `-- name: SoftDeleteCategory :one
UPDATE categories
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING ` + categoryColumns

func (q *Queries) SoftDeleteCategory(ctx context.Context, arg SoftDeleteCategoryParams) (Category, error) {
	row := q.db.QueryRowContext(ctx, softDeleteCategorySQL, arg.ID, arg.UserID, arg.Version)

	i, err := scanCategory(row)
	if err != nil {
		return Category{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const checkCategoryCycleSQL = `-- name: CheckCategoryCycle :bool
WITH RECURSIVE category_tree AS (
    SELECT id, parent_id FROM categories WHERE id = $1
    UNION ALL
    SELECT c.id, c.parent_id FROM categories c
    INNER JOIN category_tree ct ON c.id = ct.parent_id
)
SELECT EXISTS (
    SELECT 1 FROM category_tree WHERE id = $2
)`

func (q *Queries) CheckCategoryCycle(ctx context.Context, arg CheckCategoryCycleParams) (bool, error) {
	var exists bool
	err := q.db.QueryRowContext(ctx, checkCategoryCycleSQL, arg.ID, arg.RootID).Scan(&exists)
	if err != nil {
		return false, notFoundIfNoRows(err)
	}
	return exists, nil
}

const countItemsInCategorySQL = `-- name: CountItemsInCategory :one
SELECT COUNT(*) FROM items
WHERE category_id = $1 AND user_id = $2 AND deleted_at IS NULL`

func (q *Queries) CountItemsInCategory(ctx context.Context, arg CountItemsInCategoryParams) (int64, error) {
	var count int64
	err := q.db.QueryRowContext(ctx, countItemsInCategorySQL, arg.CategoryID, arg.UserID).Scan(&count)
	if err != nil {
		return 0, notFoundIfNoRows(err)
	}
	return count, nil
}

const countChildCategoriesSQL = `-- name: CountChildCategories :one
SELECT COUNT(*) FROM categories
WHERE parent_id = $1 AND user_id = $2 AND deleted_at IS NULL`

func (q *Queries) CountChildCategories(ctx context.Context, arg CountChildCategoriesParams) (int64, error) {
	var count int64
	err := q.db.QueryRowContext(ctx, countChildCategoriesSQL, arg.ParentID, arg.UserID).Scan(&count)
	if err != nil {
		return 0, notFoundIfNoRows(err)
	}
	return count, nil
}

func scanCategory(row scannable) (Category, error) {
	var i Category
	err := row.Scan(
		&i.ID,
		&i.UserID,
		&i.ParentID,
		&i.TemplateKey,
		&i.Name,
		&i.SortOrder,
		&i.Version,
		&i.ArchivedAt,
		&i.DeletedAt,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	return i, err
}
