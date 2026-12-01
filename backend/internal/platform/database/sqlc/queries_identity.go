package sqlc

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Hand-written implementations of the queries defined in
// sql/queries/identity.sql. They mirror what `sqlc generate` would produce for
// the pgx/v5 driver, so the sqlc.yaml wiring can replace them later without
// touching call sites.
//
// Contract relied upon by the domain layer: a query that finds no matching row
// returns the bare sqlc.ErrNotFound sentinel (not a wrapped error), because
// packages such as internal/auth compare it with ==.

const createUserSQL = `-- name: CreateUser :one
INSERT INTO users (
    id, email, password_hash, status
) VALUES (
    $1, $2, $3, 'active'
)
ON CONFLICT (email) DO NOTHING
RETURNING id, email, password_hash, status, created_at, updated_at`

func (q *Queries) CreateUser(ctx context.Context, arg CreateUserParams) (User, error) {
	row := q.db.QueryRowContext(ctx, createUserSQL, arg.ID, arg.Email, arg.PasswordHash)

	var i User
	err := row.Scan(
		&i.ID,
		&i.Email,
		&i.PasswordHash,
		&i.Status,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	if err != nil {
		return User{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getUserByEmailSQL = `-- name: GetUserByEmail :one
SELECT id, email, password_hash, status, created_at, updated_at FROM users
WHERE email = $1
LIMIT 1`

func (q *Queries) GetUserByEmail(ctx context.Context, email string) (User, error) {
	row := q.db.QueryRowContext(ctx, getUserByEmailSQL, email)

	var i User
	err := row.Scan(
		&i.ID,
		&i.Email,
		&i.PasswordHash,
		&i.Status,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	if err != nil {
		return User{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getUserByIDSQL = `-- name: GetUserByID :one
SELECT id, email, password_hash, status, created_at, updated_at FROM users
WHERE id = $1
LIMIT 1`

func (q *Queries) GetUserByID(ctx context.Context, id uuid.UUID) (User, error) {
	row := q.db.QueryRowContext(ctx, getUserByIDSQL, id)

	var i User
	err := row.Scan(
		&i.ID,
		&i.Email,
		&i.PasswordHash,
		&i.Status,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	if err != nil {
		return User{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const updateUserPasswordSQL = `-- name: UpdateUserPassword :one
UPDATE users
SET password_hash = $2, updated_at = now()
WHERE id = $1
RETURNING id, email, password_hash, status, created_at, updated_at`

func (q *Queries) UpdateUserPassword(ctx context.Context, arg UpdateUserPasswordParams) (User, error) {
	row := q.db.QueryRowContext(ctx, updateUserPasswordSQL, arg.ID, arg.PasswordHash)

	var i User
	err := row.Scan(
		&i.ID,
		&i.Email,
		&i.PasswordHash,
		&i.Status,
		&i.CreatedAt,
		&i.UpdatedAt,
	)
	if err != nil {
		return User{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const createInvitationSQL = `-- name: CreateInvitation :one
INSERT INTO invitations (
    id, token_hash, email, expires_at
) VALUES (
    $1, $2, $3, $4
)
RETURNING id, token_hash, email, expires_at, used_at, used_by_user_id, revoked_at, created_by, created_at`

func (q *Queries) CreateInvitation(ctx context.Context, arg CreateInvitationParams) (Invitation, error) {
	row := q.db.QueryRowContext(ctx, createInvitationSQL,
		arg.ID, arg.TokenHash, arg.Email, arg.ExpiresAt,
	)

	i, err := scanInvitation(row)
	if err != nil {
		return Invitation{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getInvitationByTokenHashSQL = `-- name: GetInvitationByTokenHash :one
SELECT id, token_hash, email, expires_at, used_at, used_by_user_id, revoked_at, created_by, created_at FROM invitations
WHERE token_hash = $1
LIMIT 1`

func (q *Queries) GetInvitationByTokenHash(ctx context.Context, tokenHash string) (Invitation, error) {
	row := q.db.QueryRowContext(ctx, getInvitationByTokenHashSQL, tokenHash)

	i, err := scanInvitation(row)
	if err != nil {
		return Invitation{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const markInvitationUsedSQL = `-- name: MarkInvitationUsed :one
UPDATE invitations
SET used_at = now(), used_by_user_id = $2
WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL
RETURNING id, token_hash, email, expires_at, used_at, used_by_user_id, revoked_at, created_by, created_at`

func (q *Queries) MarkInvitationUsed(ctx context.Context, arg MarkInvitationUsedParams) (Invitation, error) {
	row := q.db.QueryRowContext(ctx, markInvitationUsedSQL, arg.ID, arg.UsedByUserID)

	i, err := scanInvitation(row)
	if err != nil {
		return Invitation{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const revokeInvitationSQL = `-- name: RevokeInvitation :one
UPDATE invitations
SET revoked_at = now()
WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL
RETURNING id, token_hash, email, expires_at, used_at, used_by_user_id, revoked_at, created_by, created_at`

func (q *Queries) RevokeInvitation(ctx context.Context, id uuid.UUID) (Invitation, error) {
	row := q.db.QueryRowContext(ctx, revokeInvitationSQL, id)

	i, err := scanInvitation(row)
	if err != nil {
		return Invitation{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// ListInvitationsRow mirrors the columns ListInvitations selects. token_hash is
// deliberately absent: it is a secret needed only to redeem an invitation, and a
// listing that returned it would turn every operator terminal into a leak.
type ListInvitationsRow struct {
	ID           uuid.UUID
	Email        sql.NullString
	ExpiresAt    time.Time
	UsedAt       sql.NullTime
	UsedByUserID *uuid.UUID
	RevokedAt    sql.NullTime
	CreatedBy    string
	CreatedAt    time.Time
}

const listInvitationsSQL = `-- name: ListInvitations :many
SELECT id, email, expires_at, used_at, used_by_user_id, revoked_at, created_by, created_at
FROM invitations
ORDER BY created_at DESC
LIMIT $1`

func (q *Queries) ListInvitations(ctx context.Context, limit int64) ([]ListInvitationsRow, error) {
	rows, err := q.db.QueryContext(ctx, listInvitationsSQL, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ListInvitationsRow
	for rows.Next() {
		var i ListInvitationsRow
		if err := rows.Scan(
			&i.ID,
			&i.Email,
			&i.ExpiresAt,
			&i.UsedAt,
			&i.UsedByUserID,
			&i.RevokedAt,
			&i.CreatedBy,
			&i.CreatedAt,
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

const createSessionSQL = `-- name: CreateSession :one
INSERT INTO sessions (
    id, user_id, token_hash, csrf_token_hash, client, device_name, expires_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING id, user_id, token_hash, csrf_token_hash, client, device_name, expires_at, last_used_at, revoked_at, created_at`

func (q *Queries) CreateSession(ctx context.Context, arg CreateSessionParams) (Session, error) {
	row := q.db.QueryRowContext(ctx, createSessionSQL,
		arg.ID, arg.UserID, arg.TokenHash, arg.CSRFTokenHash, arg.Client, arg.DeviceName, arg.ExpiresAt,
	)

	i, err := scanSession(row)
	if err != nil {
		return Session{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getSessionByTokenHashSQL = `-- name: GetSessionByTokenHash :one
SELECT id, user_id, token_hash, csrf_token_hash, client, device_name, expires_at, last_used_at, revoked_at, created_at FROM sessions
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now()
LIMIT 1`

func (q *Queries) GetSessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	row := q.db.QueryRowContext(ctx, getSessionByTokenHashSQL, tokenHash)

	i, err := scanSession(row)
	if err != nil {
		return Session{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const revokeSessionSQL = `-- name: RevokeSession :one
UPDATE sessions
SET revoked_at = now()
WHERE id = $1
RETURNING id, user_id, token_hash, csrf_token_hash, client, device_name, expires_at, last_used_at, revoked_at, created_at`

func (q *Queries) RevokeSession(ctx context.Context, id uuid.UUID) (Session, error) {
	row := q.db.QueryRowContext(ctx, revokeSessionSQL, id)

	i, err := scanSession(row)
	if err != nil {
		return Session{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const revokeUserSessionsSQL = `-- name: RevokeUserSessions :many
UPDATE sessions
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL
RETURNING id`

func (q *Queries) RevokeUserSessions(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.db.QueryContext(ctx, revokeUserSessionsSQL, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		items = append(items, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const updateSessionLastUsedSQL = `-- name: UpdateSessionLastUsed :one
UPDATE sessions
SET last_used_at = now()
WHERE id = $1 AND revoked_at IS NULL
RETURNING id, user_id, token_hash, csrf_token_hash, client, device_name, expires_at, last_used_at, revoked_at, created_at`

func (q *Queries) UpdateSessionLastUsed(ctx context.Context, id uuid.UUID) (Session, error) {
	row := q.db.QueryRowContext(ctx, updateSessionLastUsedSQL, id)

	i, err := scanSession(row)
	if err != nil {
		return Session{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const createRecoveryTokenSQL = `-- name: CreateRecoveryToken :one
INSERT INTO account_recovery_tokens (
    id, user_id, token_hash, expires_at
) VALUES (
    $1, $2, $3, $4
)
RETURNING id, user_id, token_hash, expires_at, used_at, created_at`

func (q *Queries) CreateRecoveryToken(ctx context.Context, arg CreateRecoveryTokenParams) (RecoveryToken, error) {
	row := q.db.QueryRowContext(ctx, createRecoveryTokenSQL,
		arg.ID, arg.UserID, arg.TokenHash, arg.ExpiresAt,
	)

	i, err := scanRecoveryToken(row)
	if err != nil {
		return RecoveryToken{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const getRecoveryTokenByHashSQL = `-- name: GetRecoveryTokenByHash :one
SELECT id, user_id, token_hash, expires_at, used_at, created_at FROM account_recovery_tokens
WHERE token_hash = $1
  AND used_at IS NULL
  AND expires_at > now()
LIMIT 1`

func (q *Queries) GetRecoveryTokenByHash(ctx context.Context, tokenHash string) (RecoveryToken, error) {
	row := q.db.QueryRowContext(ctx, getRecoveryTokenByHashSQL, tokenHash)

	i, err := scanRecoveryToken(row)
	if err != nil {
		return RecoveryToken{}, notFoundIfNoRows(err)
	}
	return i, nil
}

const markRecoveryTokenUsedSQL = `-- name: MarkRecoveryTokenUsed :one
UPDATE account_recovery_tokens
SET used_at = now()
WHERE id = $1 AND used_at IS NULL
RETURNING id, user_id, token_hash, expires_at, used_at, created_at`

func (q *Queries) MarkRecoveryTokenUsed(ctx context.Context, id uuid.UUID) (RecoveryToken, error) {
	row := q.db.QueryRowContext(ctx, markRecoveryTokenUsedSQL, id)

	i, err := scanRecoveryToken(row)
	if err != nil {
		return RecoveryToken{}, notFoundIfNoRows(err)
	}
	return i, nil
}

// --- scan helpers ---

type scannable interface {
	Scan(dest ...any) error
}

func scanInvitation(row scannable) (Invitation, error) {
	var i Invitation
	err := row.Scan(
		&i.ID,
		&i.TokenHash,
		&i.Email,
		&i.ExpiresAt,
		&i.UsedAt,
		&i.UsedByUserID,
		&i.RevokedAt,
		&i.CreatedBy,
		&i.CreatedAt,
	)
	return i, err
}

func scanSession(row scannable) (Session, error) {
	var i Session
	err := row.Scan(
		&i.ID,
		&i.UserID,
		&i.TokenHash,
		&i.CSRFTokenHash,
		&i.Client,
		&i.DeviceName,
		&i.ExpiresAt,
		&i.LastUsed,
		&i.RevokedAt,
		&i.CreatedAt,
	)
	return i, err
}

func scanRecoveryToken(row scannable) (RecoveryToken, error) {
	var i RecoveryToken
	err := row.Scan(
		&i.ID,
		&i.UserID,
		&i.TokenHash,
		&i.ExpiresAt,
		&i.UsedAt,
		&i.CreatedAt,
	)
	return i, err
}

// notFoundIfNoRows translates the driver's "no rows" result into the package
// sentinel that the domain layer compares against. Any other error passes
// through unchanged.
func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
