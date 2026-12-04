package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// The item contract is what docs/openapi.yaml declares and what the web client
// already sends: integers where the schema says integer, a money value as a string of
// digits, and a write body that always carries the version the change guards on.
// These cases sit at the decoding boundary because the breakage there was quiet: the
// handler declared the year and the ratings as strings, so a create from the web
// failed to decode before the service saw anything, and an archive request flipped
// the state instead of setting it.

func TestMapItemError(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		status  int
		code    string
		message string
	}{
		{
			name:    "missing item",
			err:     fmt.Errorf("update item: %w", items.ErrItemNotFound),
			status:  http.StatusNotFound,
			message: "item not found",
		},
		{
			name:    "lost optimistic update",
			err:     fmt.Errorf("transaction failed: update item: %w", items.ErrVersionConflict),
			status:  http.StatusConflict,
			message: "item was modified concurrently, reload it and try again",
		},
		{
			name:    "category of another user",
			err:     fmt.Errorf("create item: %w", items.ErrInvalidCategory),
			status:  http.StatusUnprocessableEntity,
			message: "category_id refers to a category that was not found",
		},
		{
			name:    "domain validation keeps its code and status",
			err:     fmt.Errorf("validate: %w", items.ValidationError("purchase_price needs a currency")),
			status:  http.StatusUnprocessableEntity,
			code:    "validation_failed",
			message: "purchase_price needs a currency",
		},
		{
			name:    "domain conflict keeps its status",
			err:     fmt.Errorf("apply create: %w", items.ConflictError("an item with this identity already exists")),
			status:  http.StatusConflict,
			code:    "conflict",
			message: "an item with this identity already exists",
		},
		{
			name:   "retried create on the same identity",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23505", ConstraintName: "items_pkey"}),
			status: http.StatusConflict,
		},
		{
			name:   "broken category reference",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23503", ConstraintName: "items_category_fk"}),
			status: http.StatusUnprocessableEntity,
		},
		{
			name:   "value the schema rejects",
			err:    fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23514", ConstraintName: "items_purchase_year_valid"}),
			status: http.StatusUnprocessableEntity,
		},
		{name: "unknown", err: errors.New("connection refused"), status: http.StatusInternalServerError},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			appErr := mapItemError(tc.err)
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

func TestParseMoney(t *testing.T) {
	tests := []struct {
		name    string
		value   *string
		want    *int64
		status  int
		message string
	}{
		{name: "absent", value: nil, want: nil},
		{name: "empty string means no value", value: strPtr(""), want: nil},
		{name: "digits", value: strPtr("250"), want: int64Ptr(250)},
		{name: "surrounding spaces", value: strPtr("  1200  "), want: int64Ptr(1200)},
		{name: "zero", value: strPtr("0"), want: int64Ptr(0)},
		{
			name:    "fractional major units are not the contract",
			value:   strPtr("12.50"),
			status:  http.StatusUnprocessableEntity,
			message: "purchase_price must be an integer number of major currency units",
		},
		{name: "not a number", value: strPtr("cheapskate"), status: http.StatusUnprocessableEntity},
		{name: "beyond int64", value: strPtr("99999999999999999999"), status: http.StatusUnprocessableEntity},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, appErr := parseMoney("purchase_price", tc.value)
			if tc.status != 0 {
				if appErr == nil || appErr.Status != tc.status {
					t.Fatalf("want %d, got %v", tc.status, appErr)
				}
				if tc.message != "" && appErr.Message != tc.message {
					t.Errorf("message = %q, want %q", appErr.Message, tc.message)
				}
				return
			}
			if appErr != nil {
				t.Fatalf("valid value rejected: %v", appErr)
			}
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("value = %d, want no value", *got)
			case tc.want != nil && got == nil:
				t.Fatalf("value = nil, want %d", *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Fatalf("value = %d, want %d", *got, *tc.want)
			}
		})
	}
}

// A negative amount is read here and rejected by the service, because
// items_purchase_price_valid is a database rule that the sync path has to enforce as
// well: the transport only decides what the digits mean.
func TestParseMoneyReadsNegativeForTheServiceToReject(t *testing.T) {
	got, appErr := parseMoney("purchase_price", strPtr("-3"))
	if appErr != nil {
		t.Fatalf("valid syntax rejected: %v", appErr)
	}
	if got == nil || *got != -3 {
		t.Fatalf("value = %v, want -3 for the service to reject", got)
	}
}

func TestParseDate(t *testing.T) {
	tests := []struct {
		name   string
		value  *string
		year   int
		month  time.Month
		day    int
		status int
	}{
		{name: "absent", value: nil},
		{name: "empty string means no value", value: strPtr("")},
		{name: "the form the contract declares", value: strPtr("2024-05-06"), year: 2024, month: time.May, day: 6},
		{name: "surrounding spaces", value: strPtr("  2024-05-06 "), year: 2024, month: time.May, day: 6},
		{
			// A client that posts back a stamp it read from the server keeps the
			// calendar day it was shown, which is the day the user chose.
			name:  "a full stamp keeps its own calendar day",
			value: strPtr("2024-05-06T01:00:00+03:00"),
			year:  2024, month: time.May, day: 6,
		},
		{name: "dotted date", value: strPtr("06.05.2024"), status: http.StatusUnprocessableEntity},
		{name: "impossible month", value: strPtr("2024-13-01"), status: http.StatusUnprocessableEntity},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, appErr := parseDate("last_worn_on", tc.value)
			if tc.status != 0 {
				if appErr == nil || appErr.Status != tc.status {
					t.Fatalf("want %d, got %v", tc.status, appErr)
				}
				return
			}
			if appErr != nil {
				t.Fatalf("valid value rejected: %v", appErr)
			}
			if tc.value == nil || *tc.value == "" {
				if got != nil {
					t.Fatalf("value = %v, want no value", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("value = nil, want %04d-%02d-%02d", tc.year, tc.month, tc.day)
			}
			if got.Year() != tc.year || got.Month() != tc.month || got.Day() != tc.day {
				t.Fatalf("value = %s, want %04d-%02d-%02d", got.Format("2006-01-02"), tc.year, tc.month, tc.day)
			}
		})
	}
}

// TestDecodeItemFieldsFromWebBody is the regression for the type mismatch: the web
// client and the schema send the year and the ratings as JSON numbers, and the handler
// used to declare them as strings.
func TestDecodeItemFieldsFromWebBody(t *testing.T) {
	categoryID := uuid.New()
	body := `{"category_id":"` + categoryID.String() + `","name":"Куртка","purchase_year":1998,` +
		`"condition_rating":4,"preference_rating":5,"purchase_price":"250","price_currency":"USD",` +
		`"last_worn_on":"2024-05-06","season":"winter","status":"in_use"}`

	var req itemFieldsPayload
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("web body does not decode: %v", err)
	}

	input, appErr := req.toInput()
	if appErr != nil {
		t.Fatalf("valid web body rejected: %v", appErr)
	}
	if input.CategoryID != categoryID {
		t.Errorf("category_id = %s, want %s", input.CategoryID, categoryID)
	}
	if input.Name != "Куртка" {
		t.Errorf("name = %q", input.Name)
	}
	if input.PurchaseYear == nil || *input.PurchaseYear != 1998 {
		t.Errorf("purchase_year = %v, want 1998", input.PurchaseYear)
	}
	if input.ConditionRating == nil || *input.ConditionRating != 4 {
		t.Errorf("condition_rating = %v, want 4", input.ConditionRating)
	}
	if input.PreferenceRating == nil || *input.PreferenceRating != 5 {
		t.Errorf("preference_rating = %v, want 5", input.PreferenceRating)
	}
	if input.PurchasePrice == nil || *input.PurchasePrice != 250 {
		t.Errorf("purchase_price = %v, want 250", input.PurchasePrice)
	}
	if input.PriceCurrency == nil || *input.PriceCurrency != "USD" {
		t.Errorf("price_currency = %v, want USD", input.PriceCurrency)
	}
	if input.LastWornOn == nil || input.LastWornOn.Format("2006-01-02") != "2024-05-06" {
		t.Errorf("last_worn_on = %v, want 2024-05-06", input.LastWornOn)
	}
	if input.Status != "in_use" {
		t.Errorf("status = %q, want in_use", input.Status)
	}
}

func TestItemInputRejectsBadReferences(t *testing.T) {
	goodCategory := uuid.New().String()

	tests := []struct {
		name string
		body string
	}{
		{"missing category", `{"name":"Куртка"}`},
		{"empty category", `{"category_id":"  ","name":"Куртка"}`},
		{"category is not a UUID", `{"category_id":"nope","name":"Куртка"}`},
		{"missing name", `{"category_id":"` + goodCategory + `"}`},
		{"blank name", `{"category_id":"` + goodCategory + `","name":"   "}`},
		{"money with a separator", `{"category_id":"` + goodCategory + `","name":"Куртка","purchase_price":"1 200"}`},
		{"date the wrong way round", `{"category_id":"` + goodCategory + `","name":"Куртка","last_worn_on":"06.05.2024"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var req itemFieldsPayload
			if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
				t.Fatalf("body does not decode: %v", err)
			}
			if _, appErr := req.toInput(); appErr == nil || appErr.Status != http.StatusUnprocessableEntity {
				t.Fatalf("want 422, got %v", appErr)
			}
		})
	}
}

// TestItemPatchShape covers the two things the contract asks for and the handler used
// to ignore: the version guard is part of the body, and the fields to change arrive
// as a map. A JSON null is still treated as "leave the field alone", which is the
// known gap the null-semantics change removes.
func TestItemPatchShape(t *testing.T) {
	itemID := uuid.New()
	categoryID := uuid.New()
	body := `{"base_version":4,"fields":{"name":null,"brand":"New","purchase_year":null,` +
		`"category_id":"` + categoryID.String() + `","purchase_price":"300","last_worn_on":"2024-05-06"}}`

	var req updateItemRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("contract body does not decode: %v", err)
	}
	if req.BaseVersion != 4 {
		t.Fatalf("base_version = %d, want 4", req.BaseVersion)
	}
	// An explicit JSON null decodes into the same nil as an absent key, which is why
	// a patch cannot clear a field today. The null-semantics change closes that gap by
	// reading the raw field map; until then the behaviour is pinned here so the change
	// is noticed when it lands.
	if req.Fields.Name != nil {
		t.Fatalf("a null field decoded as %q, want it to look like an absent key", *req.Fields.Name)
	}

	patch, appErr := req.Fields.toPatch(itemID, req.BaseVersion)
	if appErr != nil {
		t.Fatalf("valid patch rejected: %v", appErr)
	}
	if patch.ID != itemID || patch.BaseVersion != 4 {
		t.Errorf("guard = (%s, %d), want (%s, 4)", patch.ID, patch.BaseVersion, itemID)
	}
	if patch.Name != nil {
		t.Errorf("a null field became a write: %q", *patch.Name)
	}
	if patch.Brand == nil || *patch.Brand != "New" {
		t.Errorf("brand = %v, want New", patch.Brand)
	}
	if patch.PurchaseYear != nil {
		t.Errorf("a null year became a write: %d", *patch.PurchaseYear)
	}
	if patch.CategoryID == nil || *patch.CategoryID != categoryID {
		t.Errorf("category_id = %v, want %s", patch.CategoryID, categoryID)
	}
	if patch.PurchasePrice == nil || *patch.PurchasePrice != 300 {
		t.Errorf("purchase_price = %v, want 300", patch.PurchasePrice)
	}
	if patch.LastWornOn == nil {
		t.Errorf("last_worn_on = nil, want the parsed day")
	}
}

func TestItemArchiveRequestIsASetNotAToggle(t *testing.T) {
	var unarchive archiveItemRequest
	if err := json.Unmarshal([]byte(`{"base_version":2,"archived":false}`), &unarchive); err != nil {
		t.Fatalf("contract body does not decode: %v", err)
	}
	if unarchive.BaseVersion != 2 || unarchive.Archived {
		t.Fatalf("decoded as %+v, want base_version 2 and archived false", unarchive)
	}

	var archive archiveItemRequest
	if err := json.Unmarshal([]byte(`{"base_version":2,"archived":true}`), &archive); err != nil {
		t.Fatalf("contract body does not decode: %v", err)
	}
	if !archive.Archived {
		t.Fatalf("archived = false, want true")
	}
}

func TestItemJSONRendersTheContract(t *testing.T) {
	itemID, categoryID := uuid.New(), uuid.New()
	year := int16(1998)
	price := int64(250)
	rating := int16(4)
	lastWorn := time.Date(2024, time.May, 6, 0, 0, 0, 0, time.UTC)
	brand := "Brand"

	item := items.Item{
		ID:              itemID,
		UserID:          uuid.New(),
		CategoryID:      categoryID,
		Name:            "Куртка",
		Brand:           &brand,
		PurchaseYear:    &year,
		PurchasePrice:   &price,
		ConditionRating: &rating,
		LastWornOn:      &lastWorn,
		Status:          "in_use",
		Version:         3,
		CreatedAt:       lastWorn,
		UpdatedAt:       lastWorn,
		StorageLocation: strPtr("Shelf"),
		DeletedAt:       &lastWorn,
	}

	encoded, err := json.Marshal(itemJSON(item))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}

	want := []string{
		"id", "category_id", "category_name", "name", "brand", "description", "purchase_year", "purchase_price",
		"price_currency", "purchase_place", "condition_rating", "preference_rating", "last_worn_on",
		"storage_location", "season", "color", "size", "status", "version", "archived_at",
		"created_at", "updated_at",
	}
	for _, key := range want {
		if _, ok := body[key]; !ok {
			t.Errorf("response is missing %q", key)
		}
	}
	if len(body) != len(want) {
		t.Errorf("response has %d keys, want %d: %s", len(body), len(want), encoded)
	}

	// The domain struct carries the account and the delete marker; neither belongs in
	// a read response, and the storage layout belongs even less.
	for _, banned := range []string{"user_id", "deleted_at", "photos", "ID", "UserID", "UpdatedAt"} {
		if _, ok := body[banned]; ok {
			t.Errorf("response publishes %q", banned)
		}
	}

	if body["id"] != itemID.String() {
		t.Errorf("id = %v", body["id"])
	}
	// A money value is a string of digits in the contract, so it never passes through
	// a float64 on the way to the client.
	if body["purchase_price"] != "250" {
		t.Errorf("purchase_price = %v, want the string \"250\"", body["purchase_price"])
	}
	if body["purchase_year"] != float64(1998) {
		t.Errorf("purchase_year = %v, want the number 1998", body["purchase_year"])
	}
	if body["condition_rating"] != float64(4) {
		t.Errorf("condition_rating = %v, want the number 4", body["condition_rating"])
	}
	if body["description"] != nil {
		t.Errorf("description = %v, want an explicit null instead of a missing key", body["description"])
	}
	if body["last_worn_on"] != "2024-05-06" {
		t.Errorf("last_worn_on = %v, want 2024-05-06", body["last_worn_on"])
	}
	if body["archived_at"] != nil {
		t.Errorf("archived_at = %v, want null for an item that is not archived", body["archived_at"])
	}
	if _, err := time.Parse(time.RFC3339, body["created_at"].(string)); err != nil {
		t.Errorf("created_at = %v is not RFC 3339", body["created_at"])
	}
}

func TestItemDetailResponseCarriesPhotos(t *testing.T) {
	itemID, photoID := uuid.New(), uuid.New()
	item := items.Item{ID: itemID, Name: "Куртка", Status: "in_use", Version: 1}
	photoList := []photos.Photo{{ID: photoID, ItemID: itemID, SortOrder: 2, Status: "ready", Version: 1}}

	body := itemJSONWithPhotos(item, photoList)

	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var rendered map[string]any
	if err := json.Unmarshal(encoded, &rendered); err != nil {
		t.Fatalf("the detail response is not JSON: %v", err)
	}

	renderedPhotos, ok := rendered["photos"].([]any)
	if !ok || len(renderedPhotos) != 1 {
		t.Fatalf("photos = %v, want one rendered photo", rendered["photos"])
	}

	entry, ok := renderedPhotos[0].(map[string]any)
	if !ok {
		t.Fatalf("photo entry = %T, want an object", renderedPhotos[0])
	}
	if entry["id"] != photoID.String() {
		t.Errorf("photo id = %v, want %s", entry["id"], photoID)
	}
	if entry["item_id"] != itemID.String() {
		t.Errorf("photo item_id = %v, want %s", entry["item_id"], itemID)
	}
	if entry["sort_order"] != float64(2) {
		t.Errorf("sort_order = %v, want 2", entry["sort_order"])
	}
	if entry["mime_type"] != nil {
		t.Errorf("mime_type = %v, want an explicit null for a photo with no content yet", entry["mime_type"])
	}

	for _, banned := range []string{"object_key", "thumbnail_key", "content_hash"} {
		if strings.Contains(string(encoded), `"`+banned+`"`) {
			t.Errorf("the detail response publishes %q: %s", banned, encoded)
		}
	}
}

func TestItemIDFromURL(t *testing.T) {
	id := uuid.New()
	req := withChiURLParams(httptest.NewRequest(http.MethodGet, "/items/"+id.String(), nil), "itemId", id.String())
	got, appErr := itemIDFromURL(req)
	if appErr != nil {
		t.Fatalf("valid id rejected: %v", appErr)
	}
	if got != id {
		t.Fatalf("id = %s, want %s", got, id)
	}

	// A malformed id reads the same as one that does not exist, so the endpoint
	// cannot be used to probe whether a resource belongs to somebody else.
	bad := withChiURLParams(httptest.NewRequest(http.MethodGet, "/items/nope", nil), "itemId", "nope")
	if _, appErr := itemIDFromURL(bad); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("malformed id: want 404, got %v", appErr)
	}

	missing := httptest.NewRequest(http.MethodGet, "/items/", nil)
	if _, appErr := itemIDFromURL(missing); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("missing id: want 400, got %v", appErr)
	}
}

func strPtr(v string) *string { return &v }

func int64Ptr(v int64) *int64 { return &v }
