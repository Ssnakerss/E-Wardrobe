package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// The photo contract is small but it is the one where the server used to answer with
// storage internals, and the reorder endpoint used to decode a body shape no client
// sent. Both are pinned here.

func TestMapPhotoError(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		status  int
		code    string
		message string
	}{
		{
			name:    "missing photo",
			err:     fmt.Errorf("delete photo: %w", photos.ErrPhotoNotFound),
			status:  http.StatusNotFound,
			message: "photo not found",
		},
		{
			name:    "item the photo belongs to is gone",
			err:     fmt.Errorf("create photo: %w", photos.ErrItemNotFound),
			status:  http.StatusNotFound,
			message: "item not found",
		},
		{
			name:    "reorder against a version the client did not read",
			err:     fmt.Errorf("transaction failed: reorder photos: %w", photos.ErrVersionConflict),
			status:  http.StatusConflict,
			message: "photo was modified concurrently, reload it and try again",
		},
		{
			name:    "domain validation keeps its code and status",
			err:     fmt.Errorf("upload: %w", photos.ValidationError("file type is not supported")),
			status:  http.StatusUnprocessableEntity,
			code:    "validation_failed",
			message: "file type is not supported",
		},
		{
			// item_photos_item_fk references items(id, user_id), so somebody else's
			// item and an item that does not exist fail in exactly the same way, and
			// both are answered as a resource that is not there.
			name:    "photo attached to an item that is not the caller's",
			err:     fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23503", ConstraintName: "item_photos_item_fk"}),
			status:  http.StatusNotFound,
			message: "item not found",
		},
		{
			name:   "a different foreign key is a payload problem",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23503", ConstraintName: "some_other_fk"}),
			status: http.StatusUnprocessableEntity,
		},
		{
			name:   "value the schema rejects",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23514", ConstraintName: "item_photos_sort_order_valid"}),
			status: http.StatusUnprocessableEntity,
		},
		{
			name:   "retried create on the same identity",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23505", ConstraintName: "item_photos_pkey"}),
			status: http.StatusConflict,
		},
		{name: "unknown", err: errors.New("connection refused"), status: http.StatusInternalServerError},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			appErr := mapPhotoError(tc.err)
			if appErr.Status != tc.status {
				t.Fatalf("status = %d, want %d (%v)", appErr.Status, tc.status, tc.err)
			}
			if tc.code != "" && appErr.Code != tc.code {
				t.Errorf("code = %q, want %q", appErr.Code, tc.code)
			}
			if tc.message != "" && appErr.Message != tc.message {
				t.Errorf("message = %q, want %q", appErr.Message, tc.message)
			}
		})
	}
}

// TestPhotoOrderBodyCoversBothShapes is the regression for the reorder body: the web
// gallery posts the photos in their new order with the version each one was read at,
// while docs/openapi.yaml describes id plus sort_order. The array position is the
// order when sort_order is absent, and the version travels to the service so a
// reorder cannot silently overwrite a newer row.
func TestPhotoOrderBodyCoversBothShapes(t *testing.T) {
	first, second := uuid.New(), uuid.New()

	var webBody updatePhotoOrderRequest
	webJSON := `{"photos":[{"id":"` + first.String() + `","version":3},` +
		`{"id":"` + second.String() + `","version":1}]}`
	if err := json.Unmarshal([]byte(webJSON), &webBody); err != nil {
		t.Fatalf("gallery body does not decode: %v", err)
	}

	orders, appErr := webBody.toOrders()
	if appErr != nil {
		t.Fatalf("gallery body rejected: %v", appErr)
	}
	if len(orders) != 2 {
		t.Fatalf("orders = %d, want 2", len(orders))
	}
	if orders[0].ID != first || orders[0].SortOrder != 0 || orders[0].Version != 3 {
		t.Errorf("first entry = %+v, want id %s at position 0 guarded by version 3", orders[0], first)
	}
	if orders[1].ID != second || orders[1].SortOrder != 1 || orders[1].Version != 1 {
		t.Errorf("second entry = %+v, want id %s at position 1 guarded by version 1", orders[1], second)
	}

	var specBody updatePhotoOrderRequest
	specJSON := `{"photos":[{"id":"` + first.String() + `","sort_order":7}]}`
	if err := json.Unmarshal([]byte(specJSON), &specBody); err != nil {
		t.Fatalf("contract body does not decode: %v", err)
	}
	orders, appErr = specBody.toOrders()
	if appErr != nil {
		t.Fatalf("contract body rejected: %v", appErr)
	}
	if orders[0].SortOrder != 7 {
		t.Errorf("sort_order = %d, want the explicit 7 rather than the array position", orders[0].SortOrder)
	}
	if orders[0].Version != 0 {
		t.Errorf("version = %d, want 0 so the service guards on the row it reads", orders[0].Version)
	}
}

func TestPhotoOrderRequestRejectsBadEntries(t *testing.T) {
	id := uuid.New()

	tests := []struct {
		name string
		body string
	}{
		{"no photos at all", `{}`},
		{"empty array", `{"photos":[]}`},
		{"entry without an id", `{"photos":[{}]}`},
		{"entry with the zero id", `{"photos":[{"id":"00000000-0000-0000-0000-000000000000"}]}`},
		{"negative sort_order", `{"photos":[{"id":"` + id.String() + `","sort_order":-1}]}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var req updatePhotoOrderRequest
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatalf("body does not decode: %v", err)
			}
			if _, appErr := req.toOrders(); appErr == nil || appErr.Status != http.StatusUnprocessableEntity {
				t.Fatalf("want 422, got %v", appErr)
			}
		})
	}
}

func TestPhotoJSONRendersTheContract(t *testing.T) {
	photoID, itemID := uuid.New(), uuid.New()
	objectKey := "users/secret/photo.jpg"
	hash := "deadbeef"
	failure := "the previous attempt failed"
	mime := "image/jpeg"
	size := int64(2048)
	width := int32(640)

	photo := photos.Photo{
		ID:              photoID,
		ItemID:          itemID,
		UserID:          uuid.New(),
		SortOrder:       3,
		Status:          photos.PhotoStatusReady,
		ObjectKey:       &objectKey,
		ThumbnailKey:    &objectKey,
		MimeType:        &mime,
		SizeBytes:       &size,
		Width:           &width,
		ContentHash:     &hash,
		ProcessingError: &failure,
		Version:         2,
	}

	encoded, err := json.Marshal(photoJSON(photo))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}

	want := []string{"id", "item_id", "sort_order", "status", "mime_type", "size_bytes", "width", "height", "version"}
	for _, key := range want {
		if _, ok := body[key]; !ok {
			t.Errorf("response is missing %q", key)
		}
	}
	if len(body) != len(want) {
		t.Errorf("response has %d keys, want %d: %s", len(body), len(want), encoded)
	}

	// A read-only endpoint has no business naming where another account's file sits
	// on disk or what its content hash is.
	for _, banned := range []string{
		"user_id", "object_key", "thumbnail_key", "content_hash", "processing_error", "deleted_at",
		"created_at", "updated_at", "UserID", "ObjectKey",
	} {
		if _, ok := body[banned]; ok {
			t.Errorf("response publishes %q", banned)
		}
	}

	if body["id"] != photoID.String() {
		t.Errorf("id = %v, want %s", body["id"], photoID)
	}
	if body["item_id"] != itemID.String() {
		t.Errorf("item_id = %v, want %s", body["item_id"], itemID)
	}
	if body["sort_order"] != float64(3) {
		t.Errorf("sort_order = %v, want 3", body["sort_order"])
	}
	if body["status"] != "ready" {
		t.Errorf("status = %v, want ready", body["status"])
	}
	if body["mime_type"] != "image/jpeg" {
		t.Errorf("mime_type = %v, want image/jpeg", body["mime_type"])
	}
	if body["height"] != nil {
		t.Errorf("height = %v, want an explicit null for a photo with no dimensions yet", body["height"])
	}
	if body["version"] != float64(2) {
		t.Errorf("version = %v, want 2", body["version"])
	}

	// The object key of the caller's own file must not leak into the body either.
	if strings.Contains(string(encoded), "secret") {
		t.Errorf("response leaks storage keys: %s", encoded)
	}
}

func TestPhotoListRendersAnEmptyArrayNotNull(t *testing.T) {
	rendered, err := json.Marshal(photoListJSON(nil))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(rendered) != "[]" {
		t.Fatalf("empty photo list = %s, want []", rendered)
	}
}

func TestPhotoIDFromURL(t *testing.T) {
	id := uuid.New()
	req := withChiURLParams(httptest.NewRequest(http.MethodDelete, "/photos/"+id.String(), nil), "photoId", id.String())
	got, appErr := photoIDFromURL(req)
	if appErr != nil {
		t.Fatalf("valid id rejected: %v", appErr)
	}
	if got != id {
		t.Fatalf("id = %s, want %s", got, id)
	}

	bad := withChiURLParams(httptest.NewRequest(http.MethodDelete, "/photos/nope", nil), "photoId", "nope")
	if _, appErr := photoIDFromURL(bad); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("malformed id: want 404, got %v", appErr)
	}

	missing := httptest.NewRequest(http.MethodDelete, "/photos/", nil)
	if _, appErr := photoIDFromURL(missing); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("missing id: want 400, got %v", appErr)
	}
}
