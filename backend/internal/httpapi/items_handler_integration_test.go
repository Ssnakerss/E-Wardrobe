package httpapi

// These tests drive the item handlers against a real PostgreSQL, which is the only way to
// see the two things the transport fixes in this pass were meant to fix: a body shaped the
// way the web client actually sends it is accepted and stored, and every accepted write
// leaves exactly one sync_changes record so the item reappears in another device's pull.
//
// The handlers are called directly, with the user id injected the way the auth middleware
// injects it. The session and CSRF layers above them are exercised by their own tests; what
// matters here is the path from a decoded body through the service to the journal and the
// rendered response, and routing a real session through it would only test chi.
//
// Gated by database.ScratchDSNEnv, so the default suite stays green without a database:
//
//	WARDROBE_TEST_DATABASE_URL=postgres://user:pass@host:5432/ward?sslmode=disable \
//	    go test -count=1 ./internal/httpapi -run Integration
//
// The scratch schema rule from internal/platform/database/scratch.go applies here too: the
// migrations run inside a private schema, and only that schema is dropped afterwards.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
	"github.com/stretchr/testify/require"
)

// restTTL bounds one test's database work.
const restTTL = 90 * time.Second

type restTestDB struct {
	pool     *database.Pool
	scratch  *database.ScratchSchema
	ctx      context.Context
	handler  *itemHandler
	userID   uuid.UUID
	category uuid.UUID
}

func newRESTIntegrationDB(t *testing.T) *restTestDB {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv(database.ScratchDSNEnv))
	if dsn == "" {
		t.Skipf("%s is not set; skipping REST integration tests", database.ScratchDSNEnv)
	}

	ctx, cancel := context.WithTimeout(context.Background(), restTTL)
	t.Cleanup(cancel)

	pool, scratch, err := database.NewScratchPool(ctx, dsn, discardLogger())
	if err != nil {
		t.Fatalf("open scratch schema: %v", err)
	}

	db := &restTestDB{
		pool:     pool,
		scratch:  scratch,
		ctx:      ctx,
		userID:   uuid.New(),
		category: uuid.New(),
	}
	t.Cleanup(db.teardown)

	if err := migration.Run(ctx, pool, discardLogger()); err != nil {
		t.Fatalf("migrate scratch schema %s: %v", scratch.Name(), err)
	}

	seedRESTRows(t, pool, ctx, db.userID, db.category)
	db.handler = wireRESTHandler(t, pool)

	return db
}

func (db *restTestDB) teardown() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := db.scratch.Drop(ctx, db.pool); err != nil {
		fmt.Printf("drop scratch schema %s: %v\n", db.scratch.Name(), err)
	}
	db.pool.Close()
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// seedRESTRows creates the account and the category its items point at. The password hash
// is a placeholder: no login is involved.
func seedRESTRows(t *testing.T, pool *database.Pool, ctx context.Context, userID, categoryID uuid.UUID) {
	t.Helper()

	stamp := time.Now().UnixNano()
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, password_hash) VALUES ($1, $2, 'integration-test-placeholder')`,
		userID, fmt.Sprintf("rest-it-%d@example.test", stamp)); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO categories (id, user_id, name, sort_order) VALUES ($1, $2, 'Outerwear', 0)`,
		categoryID, userID); err != nil {
		t.Fatalf("seed category: %v", err)
	}
}

// wireRESTHandler builds the services the way cmd/server does, so the test runs the same
// object graph production traffic runs.
func wireRESTHandler(t *testing.T, pool *database.Pool) *itemHandler {
	t.Helper()

	dir := t.TempDir()
	store, err := storage.NewLocalPhotoStorage(dir)
	if err != nil {
		t.Fatalf("photo storage: %v", err)
	}

	journal := changejournal.NewWriter(pool)
	catRepo := categories.NewRepository(pool)
	photoRepo := photos.NewRepository(pool)

	photoSvc := photos.NewService(photoRepo, store, journal, dir)
	itemSvc := items.NewService(items.NewRepository(pool), catRepo, journal)

	return newItemHandler(itemSvc, photoSvc, pool)
}

// call runs one handler with an authenticated context and, when params are given, chi URL
// parameters.
func (db *restTestDB) call(t *testing.T, h http.HandlerFunc, method, target, body string, params map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}

	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), UserIDKey, db.userID))
	for key, value := range params {
		req = withChiURLParams(req, key, value)
	}

	rec := httptest.NewRecorder()
	h(rec, req)

	return rec
}

// decodeObject decodes a successful JSON body.
func decodeObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), "unexpected body: %s", rec.Body.String())

	return body
}

// decodeError decodes the error envelope so an assertion can name the code the client sees.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) (code string, message string) {
	t.Helper()

	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope), "unexpected body: %s", rec.Body.String())

	return envelope.Error.Code, envelope.Error.Message
}

// journalState reads the three numbers that have to agree: the number of records, the
// highest seq, and what user_sync_state thinks it has handed out. They disagree the moment
// a write journals twice or allocates a seq without a record.
func (db *restTestDB) journalState(t *testing.T) (count int64, maxSeq int64, lastSeq int64) {
	t.Helper()

	err := db.pool.QueryRow(db.ctx,
		`SELECT
			COALESCE((SELECT COUNT(*) FROM sync_changes WHERE user_id = $1), 0),
			COALESCE((SELECT MAX(seq) FROM sync_changes WHERE user_id = $1), 0),
			COALESCE((SELECT last_seq FROM user_sync_state WHERE user_id = $1), 0)`,
		db.userID).Scan(&count, &maxSeq, &lastSeq)
	require.NoError(t, err)

	return count, maxSeq, lastSeq
}

func (db *restTestDB) requireJournalConsistent(t *testing.T) int64 {
	t.Helper()

	count, maxSeq, lastSeq := db.journalState(t)
	require.Equal(t, count, maxSeq, "a seq was allocated without exactly one record behind it")
	require.Equal(t, maxSeq, lastSeq, "user_sync_state.last_seq does not match the journal")

	return count
}

func (db *restTestDB) itemVersions(t *testing.T, itemID uuid.UUID) (journal []int64, rowVersion int64, deleted bool) {
	t.Helper()

	rows, err := db.pool.Query(db.ctx,
		`SELECT entity_version FROM sync_changes WHERE user_id = $1 AND entity = 'item' AND entity_id = $2 ORDER BY seq`,
		db.userID, itemID)
	require.NoError(t, err)
	for rows.Next() {
		var version int64
		require.NoError(t, rows.Scan(&version))
		journal = append(journal, version)
	}
	require.NoError(t, rows.Err())
	rows.Close()

	var deletedAt *time.Time
	err = db.pool.QueryRow(db.ctx,
		`SELECT version, deleted_at FROM items WHERE id = $1 AND user_id = $2`,
		itemID, db.userID).Scan(&rowVersion, &deletedAt)
	require.NoError(t, err, "item %s should exist", itemID)

	return journal, rowVersion, deletedAt != nil
}

// createViaHandler posts an item the way the web form sends one: numeric purchase_year and
// ratings, the price as a digit string.
func (db *restTestDB) createViaHandler(t *testing.T, name string) (map[string]any, uuid.UUID) {
	t.Helper()

	body := fmt.Sprintf(`{
		"category_id": %q,
		"name": %q,
		"purchase_year": 1998,
		"condition_rating": 4,
		"preference_rating": 3,
		"purchase_price": "25000",
		"price_currency": "RUB",
		"season": "winter"
	}`, db.category.String(), name)

	rec := db.call(t, db.handler.createItem, http.MethodPost, "/api/items", body, nil)
	require.Equal(t, http.StatusCreated, rec.Code, "body: %s", rec.Body.String())

	created := decodeObject(t, rec)
	itemID, err := uuid.Parse(fmt.Sprint(created["id"]))
	require.NoError(t, err, "id should be a UUID: %v", created["id"])

	return created, itemID
}

// TestIntegrationRESTItemRoundTripIsJournaledOnce is the end-to-end claim of the transport
// pass: a web-shaped body is accepted, the write goes through the service, the service
// journals it once, and a later read returns the row with its gallery.
func TestIntegrationRESTItemRoundTripIsJournaledOnce(t *testing.T) {
	db := newRESTIntegrationDB(t)

	created, itemID := db.createViaHandler(t, "Зимняя куртка")
	require.Equal(t, float64(1), created["version"], "a created item starts at version 1")
	require.Equal(t, float64(1998), created["purchase_year"], "a JSON number in the body is stored, not dropped")
	require.Equal(t, "25000", created["purchase_price"], "the contract renders the price as a digit string")
	require.Equal(t, "in_use", created["status"])
	require.NotContains(t, created, "user_id", "the row owner is never part of the response")
	require.NotContains(t, created, "deleted_at")

	// The photo row is seeded directly: this test is about the item write path, and the
	// journaled photo create is covered by the sync integration tests.
	photoID := uuid.New()
	if _, err := db.pool.Exec(db.ctx,
		`INSERT INTO item_photos (id, item_id, user_id, sort_order, status) VALUES ($1, $2, $3, 0, 'awaiting_upload')`,
		photoID, itemID, db.userID); err != nil {
		t.Fatalf("seed photo row: %v", err)
	}

	patchBody := `{"base_version": 1, "fields": {"name": "Куртка с капюшоном", "purchase_year": 2001, "condition_rating": 5}}`
	rec := db.call(t, db.handler.updateItem, http.MethodPatch, "/api/items/"+itemID.String(), patchBody,
		map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	patched := decodeObject(t, rec)
	require.Equal(t, float64(2), patched["version"], "an accepted update bumps the version once")
	require.Equal(t, float64(2001), patched["purchase_year"])
	require.Equal(t, float64(5), patched["condition_rating"])

	detailRec := db.call(t, db.handler.getItem, http.MethodGet, "/api/items/"+itemID.String(), "",
		map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, detailRec.Code, "body: %s", detailRec.Body.String())

	detail := decodeObject(t, detailRec)
	gallery, ok := detail["photos"].([]any)
	require.True(t, ok, "the detail response has to carry a photos array for the web gallery: %v", detail["photos"])
	require.Len(t, gallery, 1)

	first, ok := gallery[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, photoID.String(), first["id"])
	require.Equal(t, itemID.String(), first["item_id"])
	require.Equal(t, "awaiting_upload", first["status"])
	require.NotContains(t, first, "object_key", "the storage key is an internal detail")

	versions, rowVersion, _ := db.itemVersions(t, itemID)
	require.Equal(t, int64(2), rowVersion, "the read has to see the version the write produced")
	require.Equal(t, []int64{1, 2}, versions, "one record per accepted write, at the versions the writes produced")

	require.Equal(t, int64(2), db.requireJournalConsistent(t))
}

// TestIntegrationRESTPatchWithoutBaseVersionWritesNothing is the rule the previous handler
// let through: a PATCH with no version in it used to write unconditionally.
func TestIntegrationRESTPatchWithoutBaseVersionWritesNothing(t *testing.T) {
	db := newRESTIntegrationDB(t)

	_, itemID := db.createViaHandler(t, "Базовый слой")
	baseline := db.requireJournalConsistent(t)

	rec := db.call(t, db.handler.updateItem, http.MethodPatch, "/api/items/"+itemID.String(),
		`{"fields": {"name": "Без версии"}}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())

	code, message := decodeError(t, rec)
	require.Equal(t, "bad_request", code)
	require.Contains(t, message, "base_version")

	versions, rowVersion, _ := db.itemVersions(t, itemID)
	require.Equal(t, int64(1), rowVersion)
	require.Equal(t, []int64{1}, versions, "a rejected write must not add a journal record")
	require.Equal(t, baseline, db.requireJournalConsistent(t))
}

// TestIntegrationRESTStaleVersionIsConflict names the status a client can act on: 409 means
// pull and replay, and nothing was written while trying.
func TestIntegrationRESTStaleVersionIsConflict(t *testing.T) {
	db := newRESTIntegrationDB(t)

	_, itemID := db.createViaHandler(t, "Платье")

	first := db.call(t, db.handler.updateItem, http.MethodPatch, "/api/items/"+itemID.String(),
		`{"base_version": 1, "fields": {"name": "Платье миди"}}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, first.Code, "body: %s", first.Body.String())

	stale := db.call(t, db.handler.updateItem, http.MethodPatch, "/api/items/"+itemID.String(),
		`{"base_version": 1, "fields": {"name": "Конфликт"}}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusConflict, stale.Code, "body: %s", stale.Body.String())

	_, message := decodeError(t, stale)
	require.Contains(t, message, "concurrently")

	versions, rowVersion, _ := db.itemVersions(t, itemID)
	require.Equal(t, int64(2), rowVersion)
	require.Equal(t, []int64{1, 2}, versions, "the losing write must not reach the journal")
}

// TestIntegrationRESTArchiveThenDeleteTombstonesAndJournalsOnce walks an item to its end:
// the archive flags the row, the delete turns it into a tombstone, and each step leaves one
// record behind.
func TestIntegrationRESTArchiveThenDeleteTombstonesAndJournalsOnce(t *testing.T) {
	db := newRESTIntegrationDB(t)

	created, itemID := db.createViaHandler(t, "Демисезонное пальто")
	require.Nil(t, created["archived_at"], "a new item is not archived")

	archiveRec := db.call(t, db.handler.archiveItem, http.MethodPost, "/api/items/"+itemID.String()+"/archive",
		`{"base_version": 1, "archived": true}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, archiveRec.Code, "body: %s", archiveRec.Body.String())

	archived := decodeObject(t, archiveRec)
	require.NotNil(t, archived["archived_at"], "the response has to show the archive flag, not just report success")
	require.Equal(t, float64(2), archived["version"])

	deleteRec := db.call(t, db.handler.deleteItem, http.MethodDelete,
		"/api/items/"+itemID.String()+"?base_version=2", "", map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusNoContent, deleteRec.Code, "body: %s", deleteRec.Body.String())
	require.Empty(t, deleteRec.Body.String(), "a 204 carries no body")

	versions, rowVersion, isDeleted := db.itemVersions(t, itemID)
	require.True(t, isDeleted, "a delete is a tombstone")
	require.Equal(t, int64(3), rowVersion)
	require.Equal(t, []int64{1, 2, 3}, versions)
	require.Equal(t, int64(3), db.requireJournalConsistent(t))
}

// TestIntegrationRESTArchiveTwiceIsChargedAsAChange pins the archive semantics the project
// settled on: the request states a target state, and an accepted request counts as a change
// even when the item was already in that state, so a screen that taps the toggle twice costs
// two versions and two journal records. The version is what keeps this safe: a repeat that
// carries the version the item no longer has is a conflict, not another change.
func TestIntegrationRESTArchiveTwiceIsChargedAsAChange(t *testing.T) {
	db := newRESTIntegrationDB(t)

	_, itemID := db.createViaHandler(t, "Шапка")

	first := db.call(t, db.handler.archiveItem, http.MethodPost, "/api/items/"+itemID.String()+"/archive",
		`{"base_version": 1, "archived": true}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, first.Code, "body: %s", first.Body.String())
	require.Equal(t, float64(2), decodeObject(t, first)["version"])

	second := db.call(t, db.handler.archiveItem, http.MethodPost, "/api/items/"+itemID.String()+"/archive",
		`{"base_version": 2, "archived": true}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusOK, second.Code, "body: %s", second.Body.String())

	repeated := decodeObject(t, second)
	require.Equal(t, float64(3), repeated["version"],
		"the accepted repeat is charged as a change, not swallowed as a no-op")
	require.NotNil(t, repeated["archived_at"])

	stale := db.call(t, db.handler.archiveItem, http.MethodPost, "/api/items/"+itemID.String()+"/archive",
		`{"base_version": 2, "archived": true}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusConflict, stale.Code,
		"a repeat that did not pick up the new version has to pull and replay: %s", stale.Body.String())

	versions, rowVersion, _ := db.itemVersions(t, itemID)
	require.Equal(t, int64(3), rowVersion)
	require.Equal(t, []int64{1, 2, 3}, versions, "one record per accepted archive, none for the rejected one")
	require.Equal(t, int64(3), db.requireJournalConsistent(t))
}

// TestIntegrationRESTArchiveRejectsMissingVersion keeps the archive endpoint on the same
// rule as the patch endpoint: without a version there is no guard to check.
func TestIntegrationRESTArchiveRejectsMissingVersion(t *testing.T) {
	db := newRESTIntegrationDB(t)

	_, itemID := db.createViaHandler(t, "Шарф")

	rec := db.call(t, db.handler.archiveItem, http.MethodPost, "/api/items/"+itemID.String()+"/archive",
		`{"archived": true}`, map[string]string{"itemId": itemID.String()})
	require.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())

	_, message := decodeError(t, rec)
	require.Contains(t, message, "base_version")
	require.Equal(t, int64(1), db.requireJournalConsistent(t))
}
