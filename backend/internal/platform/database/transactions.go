package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Executor is the interface that wraps basic SQL execution methods.
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error)
	QueryContext(ctx context.Context, query string, args ...any) (pgx.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) pgx.Row
}

// Tx represents a database transaction.
type Tx interface {
	Executor
	Begin(ctx context.Context) (pgx.Tx, error)
}

// TxFunc is a function that executes within a transaction.
// The repository receives a transaction-bound query executor.
type TxFunc func(ctx context.Context, tx pgx.Tx) error

// TxWrapper adapts a pgx.Tx to the Executor and Tx interfaces the domain layer
// works with: pgx.Tx exposes Exec/Query/QueryRow, while Executor expects the
// context-aware methods of the same names.
type TxWrapper struct {
	tx pgx.Tx
}

// NewTxWrapper wraps an open transaction so it can be handed to repositories
// and services that take a database.Executor.
func NewTxWrapper(tx pgx.Tx) *TxWrapper {
	return &TxWrapper{tx: tx}
}

func (w *TxWrapper) ExecContext(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	return w.tx.Exec(ctx, query, args...)
}

func (w *TxWrapper) QueryContext(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	return w.tx.Query(ctx, query, args...)
}

func (w *TxWrapper) QueryRowContext(ctx context.Context, query string, args ...any) pgx.Row {
	return w.tx.QueryRow(ctx, query, args...)
}

// Begin starts a nested transaction through the savepoint mechanism of pgx.
func (w *TxWrapper) Begin(ctx context.Context) (pgx.Tx, error) {
	return w.tx.Begin(ctx)
}

// WithTransaction begins a transaction, executes fn, and commits or rolls back.
// The transaction is rolled back on any error or panic.
func WithTransaction(ctx context.Context, pool *Pool, fn TxFunc) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		if r := recover(); r != nil {
			tx.Rollback(ctx)
			panic(r)
		}
	}()

	if err := fn(ctx, tx); err != nil {
		_ = tx.Rollback(ctx)
		return fmt.Errorf("transaction failed: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
