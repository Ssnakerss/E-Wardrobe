-- name: UpsertCategory :one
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
RETURNING *;

-- name: GetCategory :one
SELECT * FROM categories
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
LIMIT 1;

-- name: ListCategories :many
SELECT * FROM categories
WHERE user_id = $1 AND deleted_at IS NULL
ORDER BY sort_order, name;

-- name: UpdateCategory :one
-- COALESCE means an absent field keeps the stored value; sqlc.narg keeps the
-- parameter nullable so that nil can mean "absent" on name and sort_order too,
-- which are NOT NULL columns.
UPDATE categories
SET
    parent_id = COALESCE(sqlc.narg(parent_id), parent_id),
    template_key = COALESCE(sqlc.narg(template_key), template_key),
    name = COALESCE(sqlc.narg(name), name),
    sort_order = COALESCE(sqlc.narg(sort_order), sort_order),
    version = version + 1,
    updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND version = sqlc.arg(version)
RETURNING *;

-- name: SoftDeleteCategory :one
UPDATE categories
SET deleted_at = now(), version = version + 1, updated_at = now()
WHERE id = $1 AND user_id = $2 AND version = $3
RETURNING *;

-- CheckCategoryCycle is deliberately not declared here. sqlc 1.29 cannot analyse
-- its recursive CTE (it rejects every way of naming the CTE's own columns), so the
-- method stays hand-written in cycle_check.go next to the generated code. If a
-- future sqlc learns to read recursive CTEs, move this query back and delete the
-- hand-written file:
--
--   WITH RECURSIVE category_tree (node_id, parent_id) AS (
--       SELECT c.id, c.parent_id FROM categories c WHERE c.id = $1
--       UNION ALL
--       SELECT c.id, c.parent_id FROM categories c
--       INNER JOIN category_tree ct ON c.id = ct.parent_id
--   )
--   SELECT EXISTS (SELECT 1 FROM category_tree WHERE node_id = $2);

-- name: CountItemsInCategory :one
SELECT COUNT(*) FROM items
WHERE category_id = $1 AND user_id = $2 AND deleted_at IS NULL;

-- name: CountChildCategories :one
SELECT COUNT(*) FROM categories
WHERE parent_id = $1 AND user_id = $2 AND deleted_at IS NULL;
