package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"  Alice@Example.COM ", "alice@example.com"},
		{"already@lower.dev", "already@lower.dev"},
		{"   ", ""},
	}

	for _, tc := range tests {
		if got := normalizeEmail(tc.in); got != tc.want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValidateClient(t *testing.T) {
	if appErr := validateClient("web"); appErr != nil {
		t.Errorf("web client rejected: %v", appErr)
	}
	if appErr := validateClient("mobile"); appErr != nil {
		t.Errorf("mobile client rejected: %v", appErr)
	}

	appErr := validateClient("desktop")
	if appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("desktop client: want 400, got %v", appErr)
	}
}

func TestValidatePassword(t *testing.T) {
	if appErr := validatePassword(strings.Repeat("a", minPasswordLen)); appErr != nil {
		t.Errorf("password of %d runes rejected: %v", minPasswordLen, appErr)
	}

	tooShort := validatePassword(strings.Repeat("a", minPasswordLen-1))
	if tooShort == nil || tooShort.Status != http.StatusUnprocessableEntity {
		t.Fatalf("short password: want 422, got %v", tooShort)
	}

	tooLong := validatePassword(strings.Repeat("a", maxPasswordLen+1))
	if tooLong == nil || tooLong.Status != http.StatusUnprocessableEntity {
		t.Fatalf("long password: want 422, got %v", tooLong)
	}

	// Multibyte passwords are measured in runes, not bytes.
	if appErr := validatePassword(strings.Repeat("ä", minPasswordLen)); appErr != nil {
		t.Errorf("multibyte password rejected: %v", appErr)
	}
}

func TestValidateRegistration(t *testing.T) {
	good := &registerRequest{
		InvitationToken: "tok",
		Password:        strings.Repeat("a", minPasswordLen),
	}

	if appErr := validateRegistration(good, "user@example.com", "web"); appErr != nil {
		t.Fatalf("valid registration rejected: %v", appErr)
	}

	cases := []struct {
		name   string
		req    *registerRequest
		email  string
		client string
		status int
	}{
		{"no invitation", &registerRequest{Password: good.Password}, "user@example.com", "web", http.StatusBadRequest},
		{"no email", good, "", "web", http.StatusBadRequest},
		{"bad client", good, "user@example.com", "tv", http.StatusBadRequest},
		{"weak password", &registerRequest{InvitationToken: "tok", Password: "short"}, "user@example.com", "web", http.StatusUnprocessableEntity},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appErr := validateRegistration(tc.req, tc.email, tc.client)
			if appErr == nil || appErr.Status != tc.status {
				t.Fatalf("want %d, got %v", tc.status, appErr)
			}
		})
	}
}

func TestMapInvitationError(t *testing.T) {
	for _, err := range []error{
		auth.ErrInvitationNotFound,
		auth.ErrInvitationExpired,
		auth.ErrInvitationRevoked,
		auth.ErrInvitationUsed,
	} {
		// Wrapped the way the domain layer wraps it.
		wrapped := fmt.Errorf("validate invitation: %w", err)

		appErr := mapInvitationError(wrapped)
		if appErr.Status != http.StatusGone {
			t.Errorf("mapInvitationError(%v) status = %d, want %d", err, appErr.Status, http.StatusGone)
		}
	}

	if appErr := mapInvitationError(errors.New("connection reset")); appErr.Status != http.StatusInternalServerError {
		t.Errorf("unknown invitation error should be 500, got %d", appErr.Status)
	}
}

func TestMapCategoryError(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
	}{
		{"not found", fmt.Errorf("get: %w", categories.ErrCategoryNotFound), http.StatusNotFound},
		{
			"version conflict",
			fmt.Errorf("transaction failed: update category: %w", categories.ErrVersionConflict),
			http.StatusConflict,
		},
		{"cycle", fmt.Errorf("move: %w", categories.ErrCycleDetected), http.StatusConflict},
		{"in use", fmt.Errorf("delete: %w", categories.ErrCategoryInUse), http.StatusUnprocessableEntity},
		{
			"duplicate name",
			fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23505", Message: "duplicate key value"}),
			http.StatusConflict,
		},
		{
			"bad parent reference",
			fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "23503", Message: "foreign key violation"}),
			http.StatusUnprocessableEntity,
		},
		{"unknown", errors.New("connection refused"), http.StatusInternalServerError},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			appErr := mapCategoryError(tc.err)
			if appErr.Status != tc.status {
				t.Fatalf("status = %d, want %d (%v)", appErr.Status, tc.status, appErr)
			}
		})
	}
}

func TestNormalizeCategoryName(t *testing.T) {
	name, appErr := normalizeCategoryName("  Верхняя одежда  ")
	if appErr != nil {
		t.Fatalf("valid name rejected: %v", appErr)
	}
	if name != "Верхняя одежда" {
		t.Fatalf("name = %q, want trimmed value", name)
	}

	if _, appErr := normalizeCategoryName("   "); appErr == nil || appErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("empty name: want 422, got %v", appErr)
	}

	if _, appErr := normalizeCategoryName(strings.Repeat("a", maxCategoryNameLen+1)); appErr == nil ||
		appErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("overlong name: want 422, got %v", appErr)
	}
}

func TestBaseVersionFromQuery(t *testing.T) {
	tests := []struct {
		query  string
		want   int64
		status int
	}{
		{"", 0, http.StatusBadRequest},
		{"v=3", 0, http.StatusBadRequest},
		{"base_version=abc", 0, http.StatusBadRequest},
		{"base_version=0", 0, http.StatusUnprocessableEntity},
		{"base_version=-2", 0, http.StatusUnprocessableEntity},
		{"base_version=7", 7, 0},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodDelete, "/categories/"+uuid.New().String()+"?"+tc.query, nil)

		version, appErr := baseVersionFromQuery(req)
		if tc.status == 0 {
			if appErr != nil {
				t.Fatalf("query %q: unexpected error %v", tc.query, appErr)
			}
			if version != tc.want {
				t.Fatalf("query %q: version = %d, want %d", tc.query, version, tc.want)
			}
			continue
		}

		if appErr == nil || appErr.Status != tc.status {
			t.Fatalf("query %q: want %d, got %v", tc.query, tc.status, appErr)
		}
	}
}

func TestCategoryIDFromURL(t *testing.T) {
	id := uuid.New()

	req := withChiURLParams(httptest.NewRequest(http.MethodPatch, "/categories/"+id.String(), nil),
		"categoryId", id.String())

	got, appErr := categoryIDFromURL(req)
	if appErr != nil {
		t.Fatalf("valid id rejected: %v", appErr)
	}
	if got != id {
		t.Fatalf("id = %s, want %s", got, id)
	}

	invalid := withChiURLParams(httptest.NewRequest(http.MethodPatch, "/categories/nope", nil), "categoryId", "nope")
	if _, appErr := categoryIDFromURL(invalid); appErr == nil || appErr.Status != http.StatusNotFound {
		t.Fatalf("invalid id: want 404, got %v", appErr)
	}

	empty := httptest.NewRequest(http.MethodPatch, "/categories/", nil)
	if _, appErr := categoryIDFromURL(empty); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("missing id: want 400, got %v", appErr)
	}
}

func TestDecodeJSON(t *testing.T) {
	rec := httptest.NewRecorder()

	var payload struct {
		Name string `json:"name"`
	}
	if appErr := decodeJSON(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"shoes"}`)), &payload); appErr != nil {
		t.Fatalf("valid body rejected: %v", appErr)
	}
	if payload.Name != "shoes" {
		t.Fatalf("decoded name = %q", payload.Name)
	}

	var empty struct{}
	if appErr := decodeJSON(rec, httptest.NewRequest(http.MethodPost, "/x", nil), &empty); appErr == nil ||
		appErr.Status != http.StatusBadRequest {
		t.Fatalf("empty body: want 400, got %v", appErr)
	}

	bad := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{not json"))
	bad.ContentLength = -1
	if appErr := decodeJSON(rec, bad, &empty); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("malformed body: want 400, got %v", appErr)
	}

	oversized := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"`+strings.Repeat("a", maxBodyBytes+10)+`"}`))
	oversized.ContentLength = -1
	if appErr := decodeJSON(rec, oversized, &empty); appErr == nil || appErr.Status != http.StatusBadRequest {
		t.Fatalf("oversized body: want 400, got %v", appErr)
	}
}

func TestRespondAuthWebSession(t *testing.T) {
	userID := uuid.New()
	csrf := "csrf-value"

	rec := httptest.NewRecorder()
	respondAuth(rec, http.StatusCreated, &sqlc.User{
		ID:     userID,
		Email:  "user@example.com",
		Status: "active",
	}, &auth.Session{
		ID:        uuid.New(),
		UserID:    userID,
		Client:    "web",
		Token:     "session-token",
		CSRFToken: &csrf,
		ExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Second),
	})

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}

	var body struct {
		User struct {
			ID     string `json:"id"`
			Email  string `json:"email"`
			Status string `json:"status"`
		} `json:"user"`
		ExpiresAt    string `json:"expires_at"`
		CSRFToken    string `json:"csrf_token"`
		SessionToken string `json:"session_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}

	if body.User.ID != userID.String() || body.User.Email != "user@example.com" || body.User.Status != "active" {
		t.Fatalf("unexpected user in response: %+v", body.User)
	}
	if body.CSRFToken != csrf {
		t.Errorf("csrf_token = %q, want %q", body.CSRFToken, csrf)
	}
	if body.ExpiresAt == "" {
		t.Error("expires_at missing")
	}
	// The web session lives in a cookie, its token must not be echoed.
	if body.SessionToken != "" {
		t.Errorf("session_token leaked for web client: %q", body.SessionToken)
	}
}

func TestRespondAuthMobileSession(t *testing.T) {
	rec := httptest.NewRecorder()
	respondAuth(rec, http.StatusOK, &sqlc.User{
		ID:     uuid.New(),
		Email:  "mobile@example.com",
		Status: "active",
	}, &auth.Session{
		Client:    "mobile",
		Token:     "bearer-token",
		ExpiresAt: time.Now().Add(time.Hour),
	})

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if body["session_token"] != "bearer-token" {
		t.Errorf("session_token = %v, want bearer-token", body["session_token"])
	}
	if _, ok := body["csrf_token"]; ok {
		t.Error("csrf_token must be absent for mobile sessions")
	}
}

func TestSetAndClearSessionCookie(t *testing.T) {
	h := &authHandler{cookieSecure: true, sessionTTL: time.Hour}

	rec := httptest.NewRecorder()
	h.setSessionCookie(rec, &auth.Session{Token: "tok", ExpiresAt: time.Now().Add(time.Hour)})

	cookie := findCookie(t, rec, sessionCookieName)
	if cookie.Value != "tok" {
		t.Errorf("cookie value = %q", cookie.Value)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie attributes wrong: %+v", cookie)
	}
	if cookie.MaxAge <= 0 {
		t.Errorf("cookie MaxAge = %d, want positive", cookie.MaxAge)
	}

	rec = httptest.NewRecorder()
	h.clearSessionCookie(rec)

	cookie = findCookie(t, rec, sessionCookieName)
	if cookie.Value != "" || cookie.MaxAge >= 0 {
		t.Errorf("cookie not cleared: %+v", cookie)
	}
}

func TestWriteErrorMapsAppErrorAndUnknown(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, Gone("invitation is invalid, expired or already used"))

	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type = %q", ct)
	}

	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if body.Error.Code != "gone" {
		t.Errorf("error code = %q, want gone", body.Error.Code)
	}

	rec = httptest.NewRecorder()
	WriteError(rec, errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("unknown error status = %d, want 500", rec.Code)
	}
}

func TestNewRouterRegistersExpectedRoutes(t *testing.T) {
	// Building the router also proves no path is registered twice: chi panics on
	// redundant routes. Dependencies are minimal stubs because registration alone
	// is what this test checks.
	catRepo := categories.NewRepository(nil)
	catSvc := categories.NewService(catRepo, nil)
	itemRepo := &items.Repository{}
	itemSvc := items.NewService(itemRepo, catRepo, nil)
	photoRepo := &photos.Repository{}
	photoSvc := photos.NewService(photoRepo, nil, nil, "")

	routes, ok := NewRouter(RouterConfig{
		CatSvc:   catSvc,
		CatRepo:  catRepo,
		ItemSvc:  itemSvc,
		PhotoSvc: photoSvc,
		PhotoRepo: photoRepo,
	}).(chi.Routes)
	if !ok {
		t.Fatal("NewRouter must return a chi.Routes value")
	}

	registered := map[string]bool{}
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		registered[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatalf("walk routes: %v", err)
	}

	want := []string{
		"POST /auth/invitations/validate",
		"POST /auth/register",
		"POST /auth/login",
		"POST /auth/logout",
		"DELETE /auth/logout",
		"POST /auth/recovery/validate",
		"POST /auth/recovery/complete",
		"GET /auth/csrf",
		"GET /auth/me",
		"GET /categories",
		"POST /categories",
		"PATCH /categories/{categoryId}",
		"DELETE /categories/{categoryId}",
		"GET /items",
		"POST /items",
		"GET /items/{itemId}",
		"PATCH /items/{itemId}",
		"DELETE /items/{itemId}",
		"POST /items/{itemId}/photos",
		"PUT /items/{itemId}/photos/{photoId}/content",
		"GET /photos/{photoId}/content",
		"DELETE /photos/{photoId}",
		"PUT /items/{itemId}/photos/order",
		"POST /sync/push",
		"GET /sync/pull",
	}

	names := make([]string, 0, len(registered))
	for route := range registered {
		names = append(names, route)
	}
	slices.Sort(names)

	for _, route := range want {
		if !registered[route] {
			t.Errorf("route %q is not registered; got %v", route, names)
		}
	}
}

// --- helpers ---

func withChiURLParams(req *http.Request, key, value string) *http.Request {
	rc := chi.NewRouteContext()
	rc.URLParams.Add(key, value)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
}

func findCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()

	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}

	t.Fatalf("cookie %q not set (headers: %v)", name, rec.Header().Values("Set-Cookie"))
	return nil
}
