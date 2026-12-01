package sqlc

// Hand-written glue around the generated layer. sqlc owns models.go, db.go,
// querier.go and every *.sql.go file; this file sits outside that set on purpose
// so that `sqlc generate` cannot overwrite it. Regenerate the rest with
// `make sqlc-gen` from the backend directory.

import (
	"context"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrNotFound is what the domain layer compares a failed read against, in both
// the `err == sqlc.ErrNotFound` and the errors.Is style. It is the driver's own
// "no rows" sentinel, so the generated code — which returns the driver error
// unwrapped — matches it without any translation layer.
var ErrNotFound = pgx.ErrNoRows

// executorDBTX adapts the executor abstraction the platform package shares with
// the domain (ExecContext/QueryContext/QueryRowContext) to the interface sqlc
// generated for pgx/v5, which uses the driver's own method names. Everything
// that reaches a repository or a service comes through those two shapes: the
// pool, and a transaction wrapped by database.TxWrapper.
type executorDBTX struct {
	exec database.Executor
}

func (e executorDBTX) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	return e.exec.ExecContext(ctx, query, args...)
}

func (e executorDBTX) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	return e.exec.QueryContext(ctx, query, args...)
}

func (e executorDBTX) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return e.exec.QueryRowContext(ctx, query, args...)
}

// NewFromExecutor binds the generated queries to whatever executor the caller is
// holding: the pool for a standalone read or write, or the transaction wrapper
// when the caller already opened one.
func NewFromExecutor(exec database.Executor) *Queries {
	return New(executorDBTX{exec: exec})
}

// NewFromTx is the same thing for a transaction handle. It stays a separate name
// because the call sites say what they are holding, and a transaction cannot be
// mistaken for the pool.
func NewFromTx(tx database.Tx) *Queries {
	return New(executorDBTX{exec: tx})
}
