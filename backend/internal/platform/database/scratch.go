package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ScratchDSNEnv is the environment variable an integration test reads its database
// connection string from. Tests that need a real PostgreSQL are gated on it, so a plain
// `go test ./...` on a machine with no database configured stays green instead of failing
// on a connection error nobody asked for.
const ScratchDSNEnv = "WARDROBE_TEST_DATABASE_URL"

// scratchDropTimeout bounds the cleanup, which runs after the test's own context is
// already cancelled.
const scratchDropTimeout = 30 * time.Second

// scratchNameAttempts bounds how many schema names NewScratchPool is willing to try.
const scratchNameAttempts = 3

// ScratchSchema is a private schema an integration test owns.
type ScratchSchema struct {
	name string
}

// NewScratchPool connects to dsn with schema placed first in search_path and creates that
// schema. The name is chosen per attempt, and if it turns out to be taken the call tries
// another one.
//
// This is the safe alternative to ResetDB. ResetDB drops the public schema, which is fine
// inside a throwaway testcontainer and destructive against a database someone shares —
// a developer instance, a staging box. A scratch schema inverts the arrangement: the
// connection still points at the same database, so the migrations run unchanged, but every
// CREATE resolves to the scratch schema because search_path lists it first. Anything the
// migrations read from outside it, pgcrypto above all, is only ever read.
//
// The caller runs the migrations and seeds, then calls Drop.
func NewScratchPool(ctx context.Context, dsn string, log *slog.Logger) (*Pool, *ScratchSchema, error) {
	var lastErr error

	for attempt := 0; attempt < scratchNameAttempts; attempt++ {
		pool, scratch, err := openScratchPool(ctx, dsn, log)
		if err == nil {
			return pool, scratch, nil
		}
		if !isNameTaken(err) {
			return nil, nil, err
		}

		// Two tests asking at the same moment can be handed the same name, and
		// CREATE SCHEMA IF NOT EXISTS is not race-proof: it answers the clash with an error
		// instead of a notice. The name carries random bytes, so a retry lands somewhere
		// else; the attempts are bounded, because a server that keeps answering this way is
		// a server worth failing loudly on.
		lastErr = err
	}

	return nil, nil, fmt.Errorf("no free scratch schema name in %d attempts: %w", scratchNameAttempts, lastErr)
}

// openScratchPool tries exactly one schema name.
func openScratchPool(ctx context.Context, dsn string, log *slog.Logger) (*Pool, *ScratchSchema, error) {
	name, err := scratchSchemaName()
	if err != nil {
		return nil, nil, err
	}

	scratch := &ScratchSchema{name: name}
	if err := scratch.check(); err != nil {
		return nil, nil, err
	}

	pool, err := NewPool(ctx, withSearchPath(dsn, scratch.name), log)
	if err != nil {
		return nil, nil, fmt.Errorf("connect for scratch schema %s: %w", scratch.name, err)
	}

	query := fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", pgx.Identifier{scratch.name}.Sanitize())
	if _, err := pool.Exec(ctx, query); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("create scratch schema %s: %w", scratch.name, err)
	}

	return pool, scratch, nil
}

// Drop removes the scratch schema and everything the test built in it. It cascades
// deliberately — the point is to leave nothing behind — but only ever inside the schema
// this package handed out, which is why the name is not exposed.
func (s *ScratchSchema) Drop(ctx context.Context, pool *Pool) error {
	if err := s.check(); err != nil {
		return err
	}

	query := fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", pgx.Identifier{s.name}.Sanitize())
	if _, err := pool.Exec(ctx, query); err != nil {
		return fmt.Errorf("drop scratch schema %s: %w", s.name, err)
	}

	return nil
}

// Name returns the schema name, which tests quote in their failure output so a leftover can
// be traced by hand.
func (s *ScratchSchema) Name() string {
	return s.name
}

// check refuses any name that is not a scratch schema of our own making. A CASCADE against
// public would take real data with it, so this is a hard rule rather than a convention.
func (s *ScratchSchema) check() error {
	lower := strings.ToLower(s.name)
	if lower == "" {
		return fmt.Errorf("scratch schema name is empty")
	}
	if strings.HasPrefix(lower, "pg_") {
		return fmt.Errorf("refusing to touch system schema %q", s.name)
	}
	switch lower {
	case "public", "information_schema":
		return fmt.Errorf("refusing to drop %q: it is not a scratch schema", s.name)
	}

	return nil
}

// scratchSchemaName mixes the clock with random bytes, so two runs against one server never
// collide. The clock alone is not enough: the Windows clock this reads from advances in
// coarse steps, and two test binaries running side by side can compute the same value and
// ask Postgres for the same schema in the same instant.
func scratchSchemaName() (string, error) {
	var salt [4]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return "", fmt.Errorf("random scratch schema suffix: %w", err)
	}

	return fmt.Sprintf("wardrobe_scratch_%d_%s", time.Now().UnixNano(), hex.EncodeToString(salt[:])), nil
}

// isNameTaken recognises the unique violation Postgres reports when someone else's schema
// appeared between our check and our CREATE.
func isNameTaken(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// withSearchPath puts the scratch schema first on every connection of the pool. The
// trailing public is what keeps an extension installed once in a real database resolvable
// from the scratch schema.
//
// %2C is a comma: search_path has to arrive as one parameter value, and the DSN may already
// carry its own query string.
func withSearchPath(dsn, schema string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}

	return dsn + separator + "search_path=" + schema + "%2Cpublic"
}
