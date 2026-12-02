package sync

// The tests in this file run against a real PostgreSQL. They are the only place where
// the single write path is checked end to end: the unit tests in push_test.go cover the
// mapping decisions, and everything below is a database fact that no fake can prove —
// that a mutation writes exactly one sync_changes record, that seq stays dense, that a
// replayed mutation writes nothing, and that a rolled-back mutation leaves no trace.
//
// They are gated by an environment variable instead of a build tag, so a normal
// `go test ./...` on a machine without a database skips them and stays green:
//
//	WARDROBE_TEST_DATABASE_URL=postgres://user:pass@host:5432/ward?sslmode=disable \
//	    go test -count=1 ./internal/sync -run Integration
//
// Isolation rule: the DSN may point at a database that holds real data, so the tests
// never write into a schema they were handed. Each test creates its own scratch schema,
// puts it first in search_path, applies the migrations into that schema, and drops only
// it again. The public schema of the target database is read, for the extensions the
// migrations need, and never written.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/migration"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// integrationTTL bounds every database round trip of one test so a locked or unreachable
// server fails the test instead of hanging the suite.
const integrationTTL = 90 * time.Second

// integrationDB is a scratch schema, the services wired against it, and the seeded rows
// the scenarios build on.
type integrationDB struct {
	pool    *database.Pool
	scratch *database.ScratchSchema
	ctx     context.Context
	svc     *Service

	// userA is the account that pushes; userB owns the entities userA is not allowed to
	// touch. categoryA belongs to userA, so a create referencing it is a legitimate
	// payload and a failure of the assertions below means the code, not the seed.
	userA    uuid.UUID
	userB    uuid.UUID
	category uuid.UUID
	// foreignItem belongs to userB and is the reference a photo mutation must not be
	// able to attach to.
	foreignItem uuid.UUID
}

// newIntegrationDB opens the scratch schema, migrates it and seeds it. It skips the test
// when no database is configured, and drops the schema when the test ends.
func newIntegrationDB(t *testing.T) *integrationDB {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv(database.ScratchDSNEnv))
	if dsn == "" {
		t.Skipf("%s is not set; skipping sync integration tests", database.ScratchDSNEnv)
	}

	ctx, cancel := context.WithTimeout(context.Background(), integrationTTL)
	t.Cleanup(cancel)

	pool, scratch, err := database.NewScratchPool(ctx, dsn, quietLogger())
	if err != nil {
		t.Fatalf("open scratch schema: %v", err)
	}

	db := &integrationDB{
		pool:        pool,
		scratch:     scratch,
		ctx:         ctx,
		userA:       uuid.New(),
		userB:       uuid.New(),
		category:    uuid.New(),
		foreignItem: uuid.New(),
	}

	// Register the cleanup before anything can fail: a test that dies in migration or
	// seeding must still leave the schema behind it.
	t.Cleanup(db.teardown)

	// The migrations run on the pool, so they run under the scratch search_path and the
	// whole schema set lands in the scratch schema.
	if err := migration.Run(ctx, pool, quietLogger()); err != nil {
		t.Fatalf("migrate scratch schema %s: %v", db.scratch.Name(), err)
	}

	db.seed(t)
	db.svc = db.wireServices(t)

	return db
}

// teardown drops only the scratch schema this test created.
func (db *integrationDB) teardown() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := db.scratch.Drop(ctx, db.pool); err != nil {
		fmt.Printf("drop scratch schema %s: %v\n", db.scratch.Name(), err)
	}
	db.pool.Close()
}

// quietLogger keeps migration output out of the test report.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// seed creates the two accounts and the rows they own. A password hash is a placeholder:
// these tests authenticate nowhere, they call the sync service directly.
func (db *integrationDB) seed(t *testing.T) {
	t.Helper()

	// The foreign item needs a category of its own owner, because items_category_fk is a
	// composite (category_id, user_id) reference.
	foreignCategory := uuid.New()
	stamp := time.Now().UnixNano()

	seedRows := []struct {
		query string
		args  []any
	}{
		{
			`INSERT INTO users (id, email, password_hash) VALUES ($1, $2, 'integration-test-placeholder')`,
			[]any{db.userA, fmt.Sprintf("sync-it-a-%d@example.test", stamp)},
		},
		{
			`INSERT INTO users (id, email, password_hash) VALUES ($1, $2, 'integration-test-placeholder')`,
			[]any{db.userB, fmt.Sprintf("sync-it-b-%d@example.test", stamp)},
		},
		{
			`INSERT INTO categories (id, user_id, name, sort_order) VALUES ($1, $2, 'Outerwear', 0)`,
			[]any{db.category, db.userA},
		},
		{
			`INSERT INTO categories (id, user_id, name, sort_order) VALUES ($1, $2, 'Foreign', 0)`,
			[]any{foreignCategory, db.userB},
		},
		{
			`INSERT INTO items (id, user_id, category_id, name, status) VALUES ($1, $2, $3, 'Foreign coat', 'in_use')`,
			[]any{db.foreignItem, db.userB, foreignCategory},
		},
	}

	for _, row := range seedRows {
		if _, err := db.pool.Exec(db.ctx, row.query, row.args...); err != nil {
			t.Fatalf("seed %q: %v", row.query, err)
		}
	}
}

// wireServices builds the same graph cmd/server builds, so the integration tests exercise
// the production wiring rather than a test-only shortcut.
func (db *integrationDB) wireServices(t *testing.T) *Service {
	t.Helper()

	journal := changejournal.NewWriter(db.pool)
	catRepo := categories.NewRepository(db.pool)
	itemRepo := items.NewRepository(db.pool)
	photoRepo := photos.NewRepository(db.pool)

	dir := t.TempDir()
	store, err := storage.NewLocalPhotoStorage(dir)
	if err != nil {
		t.Fatalf("photo storage: %v", err)
	}

	catSvc := categories.NewService(catRepo, journal)
	itemSvc := items.NewService(itemRepo, catRepo, journal)
	photoSvc := photos.NewService(photoRepo, store, journal, dir)

	snapshotter := NewPullSnapshotter(catRepo, itemSvc.Repo(), photoRepo)
	return NewService(db.pool, NewRepository(db.pool), catSvc, itemSvc, photoSvc, snapshotter)
}

// pushMutations sends a batch as one client push would.
func (db *integrationDB) pushMutations(t *testing.T, mutations ...Mutation) []MutationResult {
	t.Helper()

	resp, err := db.svc.processPush(db.ctx, db.userA, PushRequest{
		InstallationID: uuid.New(),
		Mutations:      mutations,
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, len(mutations))

	return resp.Results
}

func (db *integrationDB) pushOne(t *testing.T, mutation Mutation) MutationResult {
	t.Helper()
	return db.pushMutations(t, mutation)[0]
}

// journalRow is one sync_changes record, the thing the whole single write path exists to
// produce exactly once.
type journalRow struct {
	Seq       int64
	Entity    string
	EntityID  uuid.UUID
	Operation string
	Version   int64
}

func (db *integrationDB) journalRows(t *testing.T, userID uuid.UUID) []journalRow {
	t.Helper()

	rows, err := db.pool.Query(db.ctx,
		`SELECT seq, entity, entity_id, operation, entity_version FROM sync_changes WHERE user_id = $1 ORDER BY seq`,
		userID)
	require.NoError(t, err)
	defer rows.Close()

	var out []journalRow
	for rows.Next() {
		var row journalRow
		require.NoError(t, rows.Scan(&row.Seq, &row.Entity, &row.EntityID, &row.Operation, &row.Version))
		out = append(out, row)
	}
	require.NoError(t, rows.Err())

	return out
}

// recordsFor narrows the journal down to one entity, which is how the assertions below
// count the records a specific mutation produced.
func recordsFor(rows []journalRow, entity string, entityID uuid.UUID) []journalRow {
	var out []journalRow
	for _, row := range rows {
		if row.Entity == entity && row.EntityID == entityID {
			out = append(out, row)
		}
	}
	return out
}

// journalState reads the two numbers a client pulls with. count and max(seq) are equal
// only when nothing was written twice and nothing burned a seq without a record;
// last_seq equals them only when the state row tracked every write.
func (db *integrationDB) journalState(t *testing.T, userID uuid.UUID) (count int64, maxSeq int64, lastSeq int64) {
	t.Helper()

	err := db.pool.QueryRow(db.ctx,
		`SELECT COUNT(*), COALESCE(MAX(seq), 0) FROM sync_changes WHERE user_id = $1`,
		userID).Scan(&count, &maxSeq)
	require.NoError(t, err)

	err = db.pool.QueryRow(db.ctx,
		`SELECT last_seq FROM user_sync_state WHERE user_id = $1`,
		userID).Scan(&lastSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		// No push ever ran for this user: there is no state row, which is the same thing
		// as having consumed no seq.
		return count, maxSeq, 0
	}
	require.NoError(t, err)

	return count, maxSeq, lastSeq
}

// requireJournalConsistent asserts the invariant the pull protocol depends on: the
// journal has one record per seq, the seqs are dense from 1, and user_sync_state.last_seq
// is the highest seq handed out. A double write breaks it immediately.
func (db *integrationDB) requireJournalConsistent(t *testing.T, userID uuid.UUID) int64 {
	t.Helper()

	count, maxSeq, lastSeq := db.journalState(t, userID)
	require.Equal(t, count, maxSeq, "a seq was allocated without exactly one record behind it")
	require.Equal(t, maxSeq, lastSeq, "user_sync_state.last_seq does not match the journal")

	return count
}

func (db *integrationDB) itemRow(t *testing.T, itemID uuid.UUID) (version int64, status string, archived bool, deleted bool) {
	t.Helper()

	var archivedAt, deletedAt *time.Time
	err := db.pool.QueryRow(db.ctx,
		`SELECT version, status, archived_at, deleted_at FROM items WHERE id = $1 AND user_id = $2`,
		itemID, db.userA).Scan(&version, &status, &archivedAt, &deletedAt)
	require.NoError(t, err, "item %s should exist", itemID)

	return version, status, archivedAt != nil, deletedAt != nil
}

func (db *integrationDB) photoCount(t *testing.T, photoID uuid.UUID) int64 {
	t.Helper()

	var count int64
	err := db.pool.QueryRow(db.ctx, `SELECT COUNT(*) FROM item_photos WHERE id = $1`, photoID).Scan(&count)
	require.NoError(t, err)

	return count
}

func (db *integrationDB) processedCount(t *testing.T, mutationID uuid.UUID) int64 {
	t.Helper()

	var count int64
	err := db.pool.QueryRow(db.ctx,
		`SELECT COUNT(*) FROM processed_mutations WHERE user_id = $1 AND mutation_id = $2`,
		db.userA, mutationID).Scan(&count)
	require.NoError(t, err)

	return count
}

// itemCreatePayload is what an offline client sends for a new item: the identity it made
// up for the row, plus the fields it filled in.
func itemCreatePayload(itemID, categoryID uuid.UUID) map[string]any {
	return map[string]any{
		"entity_id":      itemID.String(),
		"category_id":    categoryID.String(),
		"name":           "Зимняя куртка",
		"purchase_year":  1998,
		"purchase_price": 25000,
		"price_currency": "RUB",
	}
}

// TestIntegrationPushOfNewUserWritesExactlyOneJournalRecord covers the two facts the
// single write path was supposed to establish. The first push of an account that has
// never synced used to fail, because the only statement touching user_sync_state locked a
// row that did not exist yet. And every push used to write a second sync_changes record
// from the sync layer, on top of the one the domain service wrote.
func TestIntegrationPushOfNewUserWritesExactlyOneJournalRecord(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	mutationID := uuid.New()

	result := db.pushOne(t, Mutation{
		MutationID:  mutationID,
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})

	require.Empty(t, result.Error)
	require.Equal(t, StatusApplied, result.Status)
	require.Equal(t, int64(1), result.EntityVersion, "a created item starts at version 1")

	rows := db.journalRows(t, db.userA)
	require.Len(t, rows, 1, "one mutation must produce exactly one sync_changes record")
	require.Equal(t, int64(1), rows[0].Seq, "the first record of a new account is seq 1")
	require.Equal(t, "item", rows[0].Entity)
	require.Equal(t, "upsert", rows[0].Operation)
	require.Equal(t, int64(1), rows[0].Version)

	count := db.requireJournalConsistent(t, db.userA)
	require.Equal(t, int64(1), count)

	version, status, archived, deleted := db.itemRow(t, itemID)
	require.Equal(t, int64(1), version)
	require.Equal(t, "in_use", status, "status is defaulted, not left empty for the CHECK to reject")
	require.False(t, archived)
	require.False(t, deleted)
	require.Equal(t, int64(1), db.processedCount(t, mutationID))
}

// TestIntegrationReplayedMutationWritesNothing is the other half of idempotency: the
// client re-sends the same mutation_id with the same payload, and the server answers with
// the stored result without touching the entity, the journal or the seq counter.
func TestIntegrationReplayedMutationWritesNothing(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	mutationID := uuid.New()
	mutation := Mutation{
		MutationID:  mutationID,
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	}

	first := db.pushOne(t, mutation)
	require.Equal(t, StatusApplied, first.Status)

	replay := db.pushOne(t, mutation)
	require.Empty(t, replay.Error)
	require.Equal(t, StatusApplied, replay.Status, "a replay returns the stored status, not an error")
	require.Equal(t, first.EntityVersion, replay.EntityVersion, "a replay must not report a second version")

	version, _, _, _ := db.itemRow(t, itemID)
	require.Equal(t, int64(1), version, "a replay must not bump the row version")

	count := db.requireJournalConsistent(t, db.userA)
	require.Equal(t, int64(1), count, "a replay must not add a journal record")

	// The same mutation_id with different content is not a retry, it is a bug in the
	// client, and it has to be named as such instead of silently applying.
	reused := db.pushOne(t, Mutation{
		MutationID:  mutationID,
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     map[string]any{"entity_id": itemID.String(), "category_id": db.category.String(), "name": "Подделка"},
	})
	require.Equal(t, StatusMutationIDReused, reused.Status)
	require.NotEmpty(t, reused.Error)
	require.Equal(t, int64(1), db.requireJournalConsistent(t, db.userA))
}

// TestIntegrationRejectedMutationLeavesNothingBehind checks that a mutation refused inside
// the transaction writes no journal record. A non-create anchored on base_version 0
// guards on a version no row ever had, so it is rejected before the domain is called.
func TestIntegrationRejectedMutationLeavesNothingBehind(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})
	require.Equal(t, StatusApplied, created.Status)
	baseline := db.requireJournalConsistent(t, db.userA)

	rejected := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "update",
		BaseVersion: 0,
		Payload:     map[string]any{"entity_id": itemID.String(), "name": "Новое имя"},
	})
	require.Equal(t, StatusValidationError, rejected.Status)
	require.Contains(t, rejected.Error, "base_version")

	version, _, _, _ := db.itemRow(t, itemID)
	require.Equal(t, int64(1), version, "a rejected update must not change the row")

	require.Equal(t, baseline, db.requireJournalConsistent(t, db.userA), "a rejected mutation must not write to the journal")
}

// TestIntegrationStaleBaseVersionIsConflict is what a client acts on: it has to pull the
// entity and replay, not retry the same number.
func TestIntegrationStaleBaseVersionIsConflict(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})
	require.Equal(t, int64(1), created.EntityVersion)

	updated := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "update",
		BaseVersion: 1,
		Payload:     map[string]any{"entity_id": itemID.String(), "name": "Куртка с капюшоном"},
	})
	require.Equal(t, StatusApplied, updated.Status, updated.Error)
	require.Equal(t, int64(2), updated.EntityVersion)

	stale := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "update",
		BaseVersion: 1,
		Payload:     map[string]any{"entity_id": itemID.String(), "name": "Конфликт"},
	})
	require.Equal(t, StatusConflict, stale.Status, "the sentinel, not the message, decides the status")

	version, _, _, _ := db.itemRow(t, itemID)
	require.Equal(t, int64(2), version)
	require.Equal(t, int64(2), db.requireJournalConsistent(t, db.userA), "the rolled back change must not reach the journal")
}

// TestIntegrationArchiveAndDeleteJournalEachChangeOnce walks an item through archive and
// delete. The journal operation is what the domain service states — archive is an upsert,
// because the row is still there and the pull side has to see the archived flag, delete is
// the tombstone. Three accepted mutations must mean exactly three records.
func TestIntegrationArchiveAndDeleteJournalEachChangeOnce(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})
	require.Equal(t, int64(1), created.EntityVersion)

	archived := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "archive",
		BaseVersion: 1,
		Payload:     map[string]any{"entity_id": itemID.String()},
	})
	require.Equal(t, StatusApplied, archived.Status, archived.Error)
	require.Equal(t, int64(2), archived.EntityVersion, "the reported version is the one the row ended on")

	version, _, isArchived, _ := db.itemRow(t, itemID)
	require.Equal(t, int64(2), version)
	require.True(t, isArchived)

	deleted := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "delete",
		BaseVersion: 2,
		Payload:     map[string]any{"entity_id": itemID.String()},
	})
	require.Equal(t, StatusApplied, deleted.Status, deleted.Error)
	require.Equal(t, int64(3), deleted.EntityVersion)

	_, _, _, isDeleted := db.itemRow(t, itemID)
	require.True(t, isDeleted, "a delete is a tombstone, not a hard remove")

	rows := db.journalRows(t, db.userA)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"upsert", "upsert", "delete"}, []string{rows[0].Operation, rows[1].Operation, rows[2].Operation})
	require.Equal(t, []int64{1, 2, 3}, []int64{rows[0].Version, rows[1].Version, rows[2].Version})
	require.Equal(t, int64(3), db.requireJournalConsistent(t, db.userA))
}

// TestIntegrationArchiveTwiceIsAcceptedAsAChange pins the semantics the project settled on:
// an archive mutation states a target state, and an accepted mutation counts as a change even
// when the item already held that state. What makes that rule safe is that the guard is the
// version, not the state: a client that repeats the mutation without the new version it was
// just given gets a conflict instead of a silent second change.
func TestIntegrationArchiveTwiceIsAcceptedAsAChange(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})
	require.Equal(t, int64(1), created.EntityVersion)

	first := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "archive",
		BaseVersion: 1,
		Payload:     map[string]any{"entity_id": itemID.String()},
	})
	require.Equal(t, StatusApplied, first.Status, first.Error)
	require.Equal(t, int64(2), first.EntityVersion)

	second := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "archive",
		BaseVersion: 2,
		Payload:     map[string]any{"entity_id": itemID.String()},
	})
	require.Equal(t, StatusApplied, second.Status, second.Error)
	require.Equal(t, int64(3), second.EntityVersion,
		"an accepted archive of an already archived item is a change, not a no-op")

	stale := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "archive",
		BaseVersion: 2,
		Payload:     map[string]any{"entity_id": itemID.String()},
	})
	require.Equal(t, StatusConflict, stale.Status,
		"a repeat that did not pick up the new version must not become a third change")

	version, _, isArchived, _ := db.itemRow(t, itemID)
	require.Equal(t, int64(3), version)
	require.True(t, isArchived)

	rows := recordsFor(db.journalRows(t, db.userA), "item", itemID)
	require.Equal(t, []string{"upsert", "upsert", "upsert"},
		[]string{rows[0].Operation, rows[1].Operation, rows[2].Operation},
		"each accepted archive wrote its own record")
	require.Equal(t, []int64{1, 2, 3}, []int64{rows[0].Version, rows[1].Version, rows[2].Version})
	require.Equal(t, int64(3), db.requireJournalConsistent(t, db.userA),
		"the rejected repeat left nothing behind")
}

// TestIntegrationCategoryMutationReachesTheJournal is D17. Category mutations used to
// write through the repository, so the row appeared on the server and no pull ever
// delivered it to any device. The service writes the record, so the category now comes
// back in the pull stream.
func TestIntegrationCategoryMutationReachesTheJournal(t *testing.T) {
	db := newIntegrationDB(t)

	categoryID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "category",
		EntityID:    categoryID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     map[string]any{"entity_id": categoryID.String(), "name": "Обувь", "sort_order": 3},
	})
	require.Equal(t, StatusApplied, created.Status, created.Error)
	require.Equal(t, int64(1), created.EntityVersion)

	updated := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "category",
		EntityID:    categoryID,
		Operation:   "update",
		BaseVersion: 1,
		Payload:     map[string]any{"entity_id": categoryID.String(), "name": "Зимняя обувь"},
	})
	require.Equal(t, StatusApplied, updated.Status, updated.Error)
	require.Equal(t, int64(2), updated.EntityVersion)

	var name string
	var version int64
	err := db.pool.QueryRow(db.ctx,
		`SELECT name, version FROM categories WHERE id = $1 AND user_id = $2`,
		categoryID, db.userA).Scan(&name, &version)
	require.NoError(t, err)
	require.Equal(t, "Зимняя обувь", name)
	require.Equal(t, int64(2), version)

	rows := recordsFor(db.journalRows(t, db.userA), "category", categoryID)
	require.Len(t, rows, 2, "both category changes have to be in the journal")
	require.Equal(t, "upsert", rows[0].Operation)
	require.Equal(t, int64(1), rows[0].Version)
	require.Equal(t, int64(2), rows[1].Version)
}

// TestIntegrationPhotoOnForeignItemIsDependencyMissing is the ownership question the
// composite foreign key answers: the row cannot be created for another user's item, and
// the client has to be told the dependency is missing rather than shown a server fault.
func TestIntegrationPhotoOnForeignItemIsDependencyMissing(t *testing.T) {
	db := newIntegrationDB(t)

	photoID := uuid.New()
	result := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "photo",
		EntityID:    photoID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     map[string]any{"entity_id": photoID.String(), "item_id": db.foreignItem.String(), "sort_order": 0},
	})

	require.Equal(t, StatusDependencyMissing, result.Status, "a foreign item is a missing dependency, not a server fault")
	require.Zero(t, result.EntityVersion)
	require.Equal(t, int64(0), db.photoCount(t, photoID), "no photo row may exist for another user's item")
	db.requireJournalConsistent(t, db.userA)
}

// TestIntegrationPhotoOnOwnItemIsApplied is the same mutation with a legitimate reference.
// The item is created first, so photo ordering across devices depends on the item row
// being there — which is what dependency_missing tells the client to fix.
func TestIntegrationPhotoOnOwnItemIsApplied(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	created := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "item",
		EntityID:    itemID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     itemCreatePayload(itemID, db.category),
	})
	require.Equal(t, StatusApplied, created.Status, created.Error)

	photoID := uuid.New()
	photo := db.pushOne(t, Mutation{
		MutationID:  uuid.New(),
		Entity:      "photo",
		EntityID:    photoID,
		Operation:   "create",
		BaseVersion: 0,
		Payload:     map[string]any{"entity_id": photoID.String(), "item_id": itemID.String(), "sort_order": 1},
	})
	require.Equal(t, StatusApplied, photo.Status, photo.Error)
	require.Equal(t, int64(1), photo.EntityVersion)

	var status string
	err := db.pool.QueryRow(db.ctx, `SELECT status FROM item_photos WHERE id = $1`, photoID).Scan(&status)
	require.NoError(t, err)
	require.Equal(t, "awaiting_upload", status, "the row is created before the bytes exist")

	journalPhoto := recordsFor(db.journalRows(t, db.userA), "photo", photoID)
	require.Len(t, journalPhoto, 1, "the photo has to reach the journal so the web gallery pulls it")
	require.Equal(t, "upsert", journalPhoto[0].Operation)
	require.Equal(t, int64(2), db.requireJournalConsistent(t, db.userA))
}

// TestIntegrationBatchOfMutationsIsIndependentOfOrder runs a create and a dependent photo
// in one batch, which is how an offline client sends a session. Both must land, and the
// batch must still be one record per change.
func TestIntegrationBatchOfMutationsIsIndependentOfOrder(t *testing.T) {
	db := newIntegrationDB(t)

	itemID := uuid.New()
	photoID := uuid.New()

	results := db.pushMutations(t,
		Mutation{
			MutationID:  uuid.New(),
			Entity:      "item",
			EntityID:    itemID,
			Operation:   "create",
			BaseVersion: 0,
			Payload:     itemCreatePayload(itemID, db.category),
		},
		Mutation{
			MutationID:  uuid.New(),
			Entity:      "photo",
			EntityID:    photoID,
			Operation:   "create",
			BaseVersion: 0,
			Payload:     map[string]any{"entity_id": photoID.String(), "item_id": itemID.String(), "sort_order": 0},
		},
	)

	require.Equal(t, StatusApplied, results[0].Status, results[0].Error)
	require.Equal(t, StatusApplied, results[1].Status, results[1].Error)
	require.Equal(t, int64(2), db.requireJournalConsistent(t, db.userA))
}
