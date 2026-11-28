package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/google/uuid"
)

const testCSRFToken = "0f1e2d3c4b5a69788796a5b4c3d2e1f0a1b2c3d4e5f60718293a4b5c6d7e8f90"

// csrfTestHandler is the downstream handler: reaching it means the middleware
// accepted the request.
func csrfTestHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

// newCSRFRequest builds a request whose session was already resolved by
// authMiddleware, so the middleware under test needs no database.
func newCSRFRequest(method, csrfHeader string, info *sessionInfo, cookie string) *http.Request {
	req := httptest.NewRequest(method, "/api/categories", http.NoBody)

	if csrfHeader != "" {
		req.Header.Set(csrfHeader, testCSRFToken)
	}

	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: cookie})
	}

	if info != nil {
		req = req.WithContext(context.WithValue(req.Context(), SessionKey, *info))
	}

	return req
}

func webSessionInfo() *sessionInfo {
	token := testCSRFToken
	return &sessionInfo{
		session: &auth.Session{
			ID:        uuid.New(),
			UserID:    uuid.New(),
			Client:    "web",
			CSRFToken: &token,
		},
		viaCookie: true,
	}
}

func doCSRF(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	csrfMiddleware(nil)(csrfTestHandler()).ServeHTTP(rec, req)
	return rec
}

func readAPIError(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()

	var payload ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return payload
}

func TestCSRFMiddlewareAllowsSafeMethods(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		rec := doCSRF(t, newCSRFRequest(method, "", webSessionInfo(), ""))
		if rec.Code != http.StatusNoContent {
			t.Errorf("%s: got %d, want %d", method, rec.Code, http.StatusNoContent)
		}
	}
}

func TestCSRFMiddlewareAllowsRequestWithMatchingToken(t *testing.T) {
	rec := doCSRF(t, newCSRFRequest(http.MethodPost, csrfHeader, webSessionInfo(), ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d body %s, want %d", rec.Code, rec.Body.String(), http.StatusNoContent)
	}
}

func TestCSRFMiddlewareRejectsMissingTokenWith419(t *testing.T) {
	rec := doCSRF(t, newCSRFRequest(http.MethodPost, "", webSessionInfo(), ""))
	if rec.Code != 419 {
		t.Fatalf("got %d body %s, want 419", rec.Code, rec.Body.String())
	}

	appErr := readAPIError(t, rec)
	if appErr.Error.Code != "csrf_token_expired" {
		t.Errorf("error code = %q, want csrf_token_expired", appErr.Error.Code)
	}
}

func TestCSRFMiddlewareRejectsWrongTokenWith419(t *testing.T) {
	req := newCSRFRequest(http.MethodPatch, csrfHeader, webSessionInfo(), "")
	// Replace the valid value with a token belonging to another session.
	req.Header.Set(csrfHeader, "1f1e2d3c4b5a69788796a5b4c3d2e1f0a1b2c3d4e5f60718293a4b5c6d7e8f90")

	rec := doCSRF(t, req)
	if rec.Code != 419 {
		t.Fatalf("got %d body %s, want 419", rec.Code, rec.Body.String())
	}
}

func TestCSRFMiddlewareAllowsBearerSessions(t *testing.T) {
	info := webSessionInfo()
	info.viaCookie = false
	info.session.Client = "mobile"

	rec := doCSRF(t, newCSRFRequest(http.MethodDelete, "", info, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d body %s, want %d", rec.Code, rec.Body.String(), http.StatusNoContent)
	}
}

func TestCSRFMiddlewareAllowsRequestWithoutSession(t *testing.T) {
	// Unauthenticated unsafe requests are rejected by authMiddleware on
	// protected routes and by the idempotent logout handler on public ones; the
	// CSRF middleware itself has nothing to check.
	rec := doCSRF(t, newCSRFRequest(http.MethodPost, "", nil, ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("got %d body %s, want %d", rec.Code, rec.Body.String(), http.StatusNoContent)
	}
}

func TestCSRFMiddlewareRejectsCookieSessionWithoutStoredToken(t *testing.T) {
	info := webSessionInfo()
	info.session.CSRFToken = nil

	rec := doCSRF(t, newCSRFRequest(http.MethodPut, csrfHeader, info, ""))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d body %s, want 403", rec.Code, rec.Body.String())
	}
}

func TestIsSafeMethod(t *testing.T) {
	safe := []string{http.MethodGet, http.MethodHead, http.MethodOptions}
	unsafe := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodTrace}

	for _, method := range safe {
		if !isSafeMethod(method) {
			t.Errorf("isSafeMethod(%q) = false, want true", method)
		}
	}

	for _, method := range unsafe {
		if isSafeMethod(method) {
			t.Errorf("isSafeMethod(%q) = true, want false", method)
		}
	}
}
