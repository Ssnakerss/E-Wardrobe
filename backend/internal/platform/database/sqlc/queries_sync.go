package sqlc

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Hand-written implementations of the queries defined in sql/queries/sync.sql.
// See queries_identity.go for the ErrNotFound contract notes.

const upsertUserSyncStateSQL = `-- name: UpsertUserSyncState :one
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 0)
ON CONFLICT (user_id) DO UPDATE SET last_seq = 0
RETURNING user_id, last_seq, updated_at`

func (q *Queries) UpsertUserSyncState(ctx context.Context, userID uuid.UUID) (UserSyncState, error) {
	row := q.db.QueryRowContext(ctx, upsertUserSyncStateSQL, userID)

	i, err := scanUserSyncState(row)
	if err != nil {
		return UserSyncState{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// EnsureUserSyncState creates the per-user sequence row if it is missing.
//
// GetOrCreateUserSyncState below locks the row with FOR UPDATE, and a row lock
// only serializes concurrent transactions once the row actually exists: two
// first-time pushes for the same user would both find no row, take nothing but a
// key-share on the index, and then race inside NextSeq. Ensuring the row exists
// before locking it makes the lock effective for the very first push as well.
const ensureUserSyncStateSQL = `-- name: EnsureUserSyncState :exec
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 0)
ON CONFLICT (user_id) DO NOTHING`

func (q *Queries) EnsureUserSyncState(ctx context.Context, userID uuid.UUID) error {
	_, err := q.db.ExecContext(ctx, ensureUserSyncStateSQL, userID)
	if err != nil {
		return fmt.Errorf("ensure user sync state: %w", err)
	}
	return nil
}

const getOrCreateUserSyncStateSQL = `-- name: GetOrCreateUserSyncState :one
SELECT user_id, last_seq, updated_at FROM user_sync_state
WHERE user_id = $1
FOR UPDATE`

func (q *Queries) GetOrCreateUserSyncState(ctx context.Context, userID uuid.UUID) (UserSyncState, error) {
	row := q.db.QueryRowContext(ctx, getOrCreateUserSyncStateSQL, userID)

	i, err := scanUserSyncState(row)
	if err != nil {
		return UserSyncState{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// nextSeqSQL differs from the plain UPDATE in sql/queries/sync.sql on purpose:
// the sequence row is created on first use. Without that, any domain write that
// journals a change before sync.Push has initialized the user's sync state
// (for example POST /api/categories) would fail with a missing-row error.
// The first allocated sequence value is still 1.
const nextSeqSQL = `-- name: NextSeq :one
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 1)
ON CONFLICT (user_id) DO UPDATE
SET last_seq = user_sync_state.last_seq + 1
RETURNING last_seq AS seq`

func (q *Queries) NextSeq(ctx context.Context, userID uuid.UUID) (int64, error) {
	var seq int64
	err := q.db.QueryRowContext(ctx, nextSeqSQL, userID).Scan(&seq)
	if err != nil {
		return 0, notFoundIfNoRows(err)
	}
	return seq, nil
}

const createSyncChangeSQL = `-- name: CreateSyncChange :exec
INSERT INTO sync_changes (
    user_id, seq, entity, entity_id, operation, entity_version, payload, changed_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, now()
)`

func (q *Queries) CreateSyncChange(ctx context.Context, arg CreateSyncChangeParams) error {
	payload := arg.Payload
	if payload == nil {
		// sync_changes.payload is NOT NULL and must hold a JSON object.
		payload = map[string]any{}
	}

	_, err := q.db.ExecContext(ctx, createSyncChangeSQL,
		arg.UserID, arg.Seq, arg.Entity, arg.EntityID, arg.Operation, arg.EntityVersion, payload,
	)
	return err
}

const listSyncChangesSQL = `-- name: ListSyncChanges :many
SELECT user_id, seq, entity, entity_id, operation, entity_version, payload, changed_at FROM sync_changes
WHERE user_id = $1 AND seq > $2
ORDER BY seq ASC
LIMIT $3 + 1`

func (q *Queries) ListSyncChanges(ctx context.Context, arg ListSyncChangesParams) ([]SyncChange, error) {
	rows, err := q.db.QueryContext(ctx, listSyncChangesSQL, arg.UserID, arg.Since, arg.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []SyncChange
	for rows.Next() {
		var i SyncChange
		if err := rows.Scan(
			&i.UserID,
			&i.Seq,
			&i.Entity,
			&i.EntityID,
			&i.Operation,
			&i.EntityVersion,
			&i.Payload,
			&i.ChangedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const createProcessedMutationSQL = `-- name: CreateProcessedMutation :exec
INSERT INTO processed_mutations (
    user_id, mutation_id, request_hash, entity, entity_id, result
) VALUES (
    $1, $2, $3, $4, $5, $6
)`

func (q *Queries) CreateProcessedMutation(ctx context.Context, arg CreateProcessedMutationParams) error {
	result := arg.Result
	if result == nil {
		// processed_mutations.result is NOT NULL and must hold a JSON object.
		result = map[string]any{}
	}

	_, err := q.db.ExecContext(ctx, createProcessedMutationSQL,
		arg.UserID, arg.MutationID, arg.RequestHash, arg.Entity, arg.EntityID, result,
	)
	return err
}

const getProcessedMutationSQL = `-- name: GetProcessedMutation :one
SELECT user_id, mutation_id, request_hash, entity, entity_id, result, created_at FROM processed_mutations
WHERE user_id = $1 AND mutation_id = $2`

func (q *Queries) GetProcessedMutation(ctx context.Context, arg GetProcessedMutationParams) (ProcessedMutation, error) {
	row := q.db.QueryRowContext(ctx, getProcessedMutationSQL, arg.UserID, arg.MutationID)

	var i ProcessedMutation
	err := row.Scan(
		&i.UserID,
		&i.MutationID,
		&i.RequestHash,
		&i.Entity,
		&i.EntityID,
		&i.Result,
		&i.CreatedAt,
	)
	if err != nil {
		return ProcessedMutation{}, notFoundIfNoRows(err)
	}
	return i, nil
}

func scanUserSyncState(row scannable) (UserSyncState, error) {
	var i UserSyncState
	err := row.Scan(
		&i.UserID,
		&i.LastSeq,
		&i.UpdatedAt,
	)
	return i, err
}
