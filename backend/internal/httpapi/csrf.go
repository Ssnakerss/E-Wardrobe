package httpapi

import (
	"crypto/subtle"
	"net/http"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
)

// csrfHeader carries the token that GET /auth/csrf issued for the session. The
// web client reads it from web/src/api/csrf.ts and attaches it to every unsafe
// method, so the name is part of the browser contract.
const csrfHeader = "X-CSRF-Token"

// csrfMiddleware enforces the CSRF check for cookie-authenticated state
// changes. A browser attaches the session cookie to a cross-site request on its
// own, so without this check a third-party page could perform writes through a
// logged-in session. Bearer clients (mobile) are exempt: no browser adds an
// Authorization header by itself.
//
// A missing or stale token is answered with 419 rather than 403 on purpose —
// web/src/api/client.ts reacts to 419 by fetching a fresh token and repeating
// the request once, which is what should happen when a page kept an outdated
// token after the session was replaced.
func csrfMiddleware(pool *database.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			info, resolved := sessionFromContext(r)
			if !resolved {
				// Routes outside the authenticated group (logout) still need the
				// check, so resolve the cookie session here.
				if token := extractCookieToken(r); token != "" && pool != nil {
					if session, err := auth.GetSession(r.Context(), sqlc.New(pool), token); err == nil {
						info = sessionInfo{session: session, viaCookie: true}
					}
					// An unknown or already expired session has no state left to
					// forge: let the request continue and answer idempotently.
				}
			}

			if !info.viaCookie {
				next.ServeHTTP(w, r)
				return
			}

			stored := ""
			if info.session.CSRFToken != nil {
				stored = *info.session.CSRFToken
			}

			if stored == "" {
				// The schema requires a CSRF token for every web session, so an
				// empty value means a mobile session is being used through a cookie.
				WriteError(w, Forbidden("session does not support CSRF tokens"))
				return
			}

			provided := r.Header.Get(csrfHeader)
			if provided == "" {
				WriteError(w, CSRFExpired(csrfHeader+" header is required"))
				return
			}

			if subtle.ConstantTimeCompare([]byte(provided), []byte(stored)) != 1 {
				WriteError(w, CSRFExpired(csrfHeader+" does not match the session"))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// isSafeMethod reports whether the method is defined by RFC 9110 as safe, that
// is it must not carry side effects and therefore does not need CSRF protection.
func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}
