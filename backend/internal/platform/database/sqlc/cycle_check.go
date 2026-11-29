package sqlc

// CheckCategoryCycle is the one query in this package that is not generated.
// sqlc 1.29 refuses to analyse a statement that reads the columns of its own
// recursive CTE: every way of naming them is rejected, both qualified and
// unqualified. sql/queries/categories.sql carries the same statement as a
// comment, so the SQL still lives next to its siblings; when a sqlc release
// learns recursive CTEs, move the query back there and delete this file.

import (
	"context"

	"github.com/google/uuid"
)

const checkCategoryCycleSQL = `WITH RECURSIVE category_tree (node_id, parent_id) AS (
    SELECT c.id, c.parent_id FROM categories c WHERE c.id = $1
    UNION ALL
    SELECT c.id, c.parent_id FROM categories c
    INNER JOIN category_tree ct ON c.id = ct.parent_id
)
SELECT EXISTS (
    SELECT 1 FROM category_tree WHERE node_id = $2
)`

// CheckCategoryCycleParams names its fields the way the category repository
// calls them: ID is the category whose subtree is walked, RootID is the category
// that would become its ancestor.
type CheckCategoryCycleParams struct {
	ID     uuid.UUID
	RootID uuid.UUID
}

// CheckCategoryCycle reports whether RootID sits somewhere below ID, which is
// exactly the move that would close a loop in the category tree.
func (q *Queries) CheckCategoryCycle(ctx context.Context, arg CheckCategoryCycleParams) (bool, error) {
	var exists bool
	err := q.db.QueryRow(ctx, checkCategoryCycleSQL, arg.ID, arg.RootID).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}
