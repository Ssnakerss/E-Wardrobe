-- name: UpsertUserSyncState :one
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 0)
ON CONFLICT (user_id) DO UPDATE SET last_seq = 0
RETURNING *;

-- name: EnsureUserSyncState :exec
-- Idempotent creation of the per-user sequence row. The lock in
-- GetOrCreateUserSyncState is a row lock: it can only serialize pushes once the
-- row exists, so the row has to be created before it is locked.
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 0)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetOrCreateUserSyncState :one
SELECT * FROM user_sync_state
WHERE user_id = $1
FOR UPDATE;

-- name: NextSeq :one
-- The sequence row is created on first use so that domain writes which journal
-- a change before sync.Push initialized the user's sync state (for example
-- POST /api/categories) still allocate a valid sequence. First value is 1.
INSERT INTO user_sync_state (user_id, last_seq)
VALUES ($1, 1)
ON CONFLICT (user_id) DO UPDATE
SET last_seq = user_sync_state.last_seq + 1
RETURNING last_seq AS seq;

-- name: CreateSyncChange :exec
INSERT INTO sync_changes (
    user_id, seq, entity, entity_id, operation, entity_version, payload, changed_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, now()
);

-- name: ListSyncChanges :many
-- One row more than the page: the pull path uses the extra row to say whether
-- another page exists. The arguments are named so the generated parameter struct
-- says what each one is, and the cast to bigint keeps the arithmetic in SQL.
SELECT * FROM sync_changes
WHERE user_id = sqlc.arg(user_id) AND seq > sqlc.arg(since)
ORDER BY seq ASC
LIMIT sqlc.arg(page_size)::bigint + 1;

-- name: CreateProcessedMutation :exec
INSERT INTO processed_mutations (
    user_id, mutation_id, request_hash, entity, entity_id, result
) VALUES (
    $1, $2, $3, $4, $5, $6
);

-- name: GetProcessedMutation :one
SELECT * FROM processed_mutations
WHERE user_id = $1 AND mutation_id = $2;
