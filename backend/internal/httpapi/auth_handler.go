package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const (
	sessionCookieName = "wardrobe_session"

	// minPasswordLen mirrors the OpenAPI contract (minLength: 12).
	minPasswordLen = 12
	maxPasswordLen = 128

	// maxBodyBytes caps auth request bodies.
	maxBodyBytes = 1 << 20
)

// authHandler serves the authentication endpoints (register, login, logout,
// session introspection, invitations and password recovery).
type authHandler struct {
	pool           *database.Pool
	cookieSecure   bool
	sessionTTL     time.Duration
	trustedProxies []string
}

func newAuthHandler(cfg RouterConfig) *authHandler {
	ttl := cfg.SessionTTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	return &authHandler{
		pool:           cfg.Pool,
		cookieSecure:   cfg.CookieSecure,
		sessionTTL:     ttl,
		trustedProxies: cfg.TrustedProxies,
	}
}

// registerRoutes mounts the auth endpoints. These run without the auth
// middleware: the public endpoints have no credentials yet, and the session
// bound ones (logout, csrf, me) resolve the session themselves so that logout
// stays idempotent and /auth/me can answer "not authenticated" with a 401.
func (h *authHandler) registerRoutes(r chi.Router) {
	// Rate-limited public auth endpoints
	rateLimited := r.With(
		rateLimitMiddleware(authRateLimiters.validate, "validate", h.trustedProxies),
	)
	rateLimited.Post("/auth/invitations/validate", h.validateInvitation)

	rateLimited = r.With(
		rateLimitMiddleware(authRateLimiters.register, "register", h.trustedProxies),
	)
	rateLimited.Post("/auth/register", h.register)

	rateLimited = r.With(
		rateLimitMiddleware(authRateLimiters.login, "login", h.trustedProxies),
	)
	rateLimited.Post("/auth/login", h.login)

	// Logout changes state through the session cookie, so it goes through the
	// CSRF check. It stays idempotent: an unknown or already revoked session is
	// not looked up as an error, the handler still clears the cookie and answers
	// 204.
	sessionScoped := r.With(csrfMiddleware(h.pool))
	sessionScoped.Post("/auth/logout", h.logout)
	// The web client logs out with DELETE while the OpenAPI contract declares
	// POST. Logout is idempotent, so both verbs are accepted until the contract
	// and the client are aligned.
	sessionScoped.Delete("/auth/logout", h.logout)

	rateLimited = r.With(
		rateLimitMiddleware(authRateLimiters.recovery, "recovery", h.trustedProxies),
	)
	rateLimited.Post("/auth/recovery/validate", h.recoveryValidate)
	rateLimited.Post("/auth/recovery/complete", h.recoveryComplete)

	r.Get("/auth/csrf", h.csrf)
	r.Get("/auth/me", h.me)
}

type loginRequest struct {
	Email      string  `json:"email"`
	Password   string  `json:"password"`
	Client     string  `json:"client"`
	DeviceName *string `json:"device_name"`
}

type registerRequest struct {
	InvitationToken string  `json:"invitation_token"`
	Email           string  `json:"email"`
	Password        string  `json:"password"`
	Client          string  `json:"client"`
	DeviceName      *string `json:"device_name"`
}

// validateInvitation reports whether an invitation token can still be used.
func (h *authHandler) validateInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		InvitationToken string `json:"invitation_token"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	token := strings.TrimSpace(req.InvitationToken)
	if token == "" {
		WriteError(w, BadRequest("invitation_token is required"))
		return
	}

	q := sqlc.New(h.pool)
	inv, err := auth.ValidateInvitation(r.Context(), q, token)
	if err != nil {
		WriteError(w, mapInvitationError(err))
		return
	}

	RespondOK(w, map[string]any{
		"email":      inv.Email,
		"expires_at": inv.ExpiresAt,
	})
}

// register creates a user from a valid invitation and opens a session.
func (h *authHandler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	email := normalizeEmail(req.Email)
	client := requestClient(req.Client)
	req.DeviceName = normalizeDeviceName(req.DeviceName)

	if appErr := validateRegistration(&req, email, client); appErr != nil {
		WriteError(w, appErr)
		return
	}

	q := sqlc.New(h.pool)
	inv, err := auth.ValidateInvitation(r.Context(), q, req.InvitationToken)
	if err != nil {
		WriteError(w, mapInvitationError(err))
		return
	}

	// An invitation bound to an address may only register that address.
	if inv.Email != nil && !strings.EqualFold(*inv.Email, email) {
		WriteError(w, ValidationError("email does not match the invitation"))
		return
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		WriteError(w, InternalError("failed to create user"))
		return
	}

	var (
		user    *sqlc.User
		session *auth.Session
		aborted *AppError
	)

	err = database.WithTransaction(r.Context(), h.pool, func(ctx context.Context, pgTx pgx.Tx) error {
		tq := sqlc.NewFromExecutor(database.NewTxWrapper(pgTx))

		created, err := auth.CreateUser(ctx, tq, email, passwordHash)
		if err != nil {
			if errors.Is(err, sqlc.ErrNotFound) {
				// ON CONFLICT DO NOTHING returned no row: the address is taken.
				aborted = Conflict("email is already registered")
				return errAborted
			}
			return err
		}
		user = created

		if err := auth.MarkInvitationUsed(ctx, tq, inv.ID, user.ID); err != nil {
			if errors.Is(err, auth.ErrInvitationUsed) {
				aborted = Gone("invitation is no longer usable")
				return errAborted
			}
			return err
		}

		createdSession, err := auth.CreateSession(ctx, tq, user.ID, client, req.DeviceName, h.sessionTTL)
		if err != nil {
			return err
		}
		session = createdSession

		return nil
	})

	if aborted != nil {
		WriteError(w, aborted)
		return
	}
	if err != nil {
		WriteError(w, InternalError("failed to create user"))
		return
	}

	h.setSessionCookie(w, session)
	respondAuth(w, http.StatusCreated, user, session)
}

// login exchanges credentials for a session.
func (h *authHandler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	email := normalizeEmail(req.Email)
	client := requestClient(req.Client)
	req.DeviceName = normalizeDeviceName(req.DeviceName)

	if email == "" || req.Password == "" {
		WriteError(w, BadRequest("email and password are required"))
		return
	}
	if appErr := validateClient(client); appErr != nil {
		WriteError(w, appErr)
		return
	}

	q := sqlc.New(h.pool)
	user, err := auth.AuthenticateUser(r.Context(), q, email, req.Password)
	if err != nil {
		var reason string
		switch {
		case errors.Is(err, auth.ErrUserNotFound):
			reason = "user not found"
		case errors.Is(err, auth.ErrInvalidPassword):
			reason = "invalid password"
		case errors.Is(err, auth.ErrUserDisabled):
			reason = "user disabled"
		default:
			reason = "authentication failed"
		}
		slog.Warn("login failed", "email", email, "reason", reason, "request_id", getReqID(r))
		WriteError(w, Unauthorized("invalid credentials"))
		return
	}

	if user.Status != "active" {
		WriteError(w, Forbidden("account is not active"))
		return
	}

	session, err := auth.CreateSession(r.Context(), q, user.ID, client, req.DeviceName, h.sessionTTL)
	if err != nil {
		WriteError(w, InternalError("failed to create session"))
		return
	}

	h.setSessionCookie(w, session)
	respondAuth(w, http.StatusOK, user, session)
}

// logout revokes the current session and clears the cookie. It is idempotent:
// an unknown or already revoked session still yields 204.
func (h *authHandler) logout(w http.ResponseWriter, r *http.Request) {
	if token := sessionTokenFromRequest(r); token != "" {
		q := sqlc.New(h.pool)
		session, err := auth.GetSession(r.Context(), q, token)
		if err == nil {
			if err := auth.RevokeSession(r.Context(), q, session.ID); err != nil {
				WriteError(w, InternalError("failed to revoke session"))
				return
			}
		} else if !errors.Is(err, auth.ErrSessionExpired) {
			WriteError(w, InternalError("failed to revoke session"))
			return
		}
	}

	h.clearSessionCookie(w)
	RespondNoContent(w)
}

// csrf returns the CSRF token bound to the current web session.
func (h *authHandler) csrf(w http.ResponseWriter, r *http.Request) {
	token := sessionTokenFromRequest(r)
	if token == "" {
		WriteError(w, Unauthorized("missing authentication"))
		return
	}

	csrfToken, err := auth.GetCSRFToken(r.Context(), sqlc.New(h.pool), token)
	if err != nil {
		if errors.Is(err, auth.ErrSessionExpired) {
			WriteError(w, Unauthorized("invalid session"))
			return
		}
		// Sessions without a CSRF value are the mobile (bearer token) ones.
		WriteError(w, Forbidden("session does not use CSRF tokens"))
		return
	}

	RespondOK(w, map[string]any{"csrf_token": csrfToken})
}

// me returns the user the current session belongs to.
func (h *authHandler) me(w http.ResponseWriter, r *http.Request) {
	token := sessionTokenFromRequest(r)
	if token == "" {
		WriteError(w, Unauthorized("missing authentication"))
		return
	}

	q := sqlc.New(h.pool)
	session, err := auth.GetSession(r.Context(), q, token)
	if err != nil {
		WriteError(w, Unauthorized("invalid session"))
		return
	}

	user, err := q.GetUserByID(r.Context(), session.UserID)
	if err != nil {
		WriteError(w, Unauthorized("invalid session"))
		return
	}

	// Flat user object, per the OpenAPI /auth/me schema (components User).
	RespondOK(w, map[string]any{
		"id":     user.ID,
		"email":  user.Email,
		"status": user.Status,
	})
}

func (h *authHandler) recoveryValidate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecoveryToken string `json:"recovery_token"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	token := strings.TrimSpace(req.RecoveryToken)
	if token == "" {
		WriteError(w, BadRequest("recovery_token is required"))
		return
	}

	userID, err := auth.ValidateRecoveryToken(r.Context(), sqlc.New(h.pool), token)
	if err != nil {
		WriteError(w, Gone("recovery token is invalid or expired"))
		return
	}

	RespondOK(w, map[string]any{"user_id": userID})
}

func (h *authHandler) recoveryComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecoveryToken string `json:"recovery_token"`
		NewPassword   string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	token := strings.TrimSpace(req.RecoveryToken)
	if token == "" {
		WriteError(w, BadRequest("recovery_token is required"))
		return
	}
	if appErr := validatePassword(req.NewPassword); appErr != nil {
		WriteError(w, appErr)
		return
	}

	q := sqlc.New(h.pool)
	if _, err := auth.ValidateRecoveryToken(r.Context(), q, token); err != nil {
		WriteError(w, Gone("recovery token is invalid or expired"))
		return
	}

	if err := auth.CompleteRecovery(r.Context(), q, token, req.NewPassword); err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			WriteError(w, Gone("recovery token is invalid or expired"))
			return
		}
		WriteError(w, InternalError("failed to reset password"))
		return
	}

	// Password changed: every session was revoked, so drop the cookie too.
	h.clearSessionCookie(w)
	RespondOK(w, map[string]any{"message": "password updated"})
}

// --- helpers ---

// errAborted unwinds the transaction when a request-level error was already
// mapped to an AppError, so WithTransaction rolls back without logging an
// internal failure.
var errAborted = errors.New("request aborted")

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) *AppError {
	defer func() {
		if r.Body != nil {
			_ = r.Body.Close()
		}
	}()

	if r.Body == nil || r.ContentLength == 0 {
		return BadRequest("request body is required")
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return BadRequest(jsonUnknownFieldError(err))
	}
	return nil
}

// sessionTokenFromRequest reads the session token from the Authorization
// header (mobile) or the session cookie (web).
func sessionTokenFromRequest(r *http.Request) string {
	if token := extractBearerToken(r); token != "" {
		return token
	}
	return extractCookieToken(r)
}

// getReqID extracts the request ID from chi's RequestID middleware context.
func getReqID(r *http.Request) string {
	if rid := r.Context().Value(requestIDCtxKey); rid != nil {
		return rid.(string)
	}
	return ""
}

// normalizeEmail keeps the HTTP layer and the operator CLI on one rule: the
// schema only accepts e-mails that are already lower(btrim(email)).
func normalizeEmail(email string) string {
	return auth.NormalizeEmail(email)
}

func requestClient(client string) string {
	if client == "" {
		return "web"
	}
	return client
}

func normalizeDeviceName(name *string) *string {
	if name == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*name)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateClient(client string) *AppError {
	if client != "web" && client != "mobile" {
		return BadRequest("client must be web or mobile")
	}
	return nil
}

func validatePassword(password string) *AppError {
	n := utf8.RuneCountInString(password)
	if n < minPasswordLen || n > maxPasswordLen {
		return ValidationError("password must be between 12 and 128 characters")
	}
	return nil
}

func validateRegistration(req *registerRequest, email, client string) *AppError {
	if strings.TrimSpace(req.InvitationToken) == "" {
		return BadRequest("invitation_token is required")
	}
	if email == "" {
		return BadRequest("email is required")
	}
	if appErr := validateClient(client); appErr != nil {
		return appErr
	}
	return validatePassword(req.Password)
}

// mapInvitationError turns an invitation validation failure into the status
// the client expects: an unusable token is gone (410), anything else is 500.
func mapInvitationError(err error) *AppError {
	switch {
	case errors.Is(err, auth.ErrInvitationNotFound),
		errors.Is(err, auth.ErrInvitationExpired),
		errors.Is(err, auth.ErrInvitationRevoked),
		errors.Is(err, auth.ErrInvitationUsed):
		return Gone("invitation is invalid, expired or already used")
	default:
		return InternalError("failed to validate invitation")
	}
}

func (h *authHandler) setSessionCookie(w http.ResponseWriter, s *auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.Token,
		Path:     "/",
		Expires:  s.ExpiresAt,
		MaxAge:   int(time.Until(s.ExpiresAt) / time.Second),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *authHandler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// respondAuth writes the AuthResponse body. Web sessions get the CSRF token
// (the cookie carries the session), mobile ones get the bearer token back.
func respondAuth(w http.ResponseWriter, status int, user *sqlc.User, s *auth.Session) {
	resp := map[string]any{
		"user": map[string]any{
			"id":     user.ID,
			"email":  user.Email,
			"status": user.Status,
		},
		"expires_at": s.ExpiresAt,
	}

	if s.Client == "mobile" {
		resp["session_token"] = s.Token
	}
	if s.CSRFToken != nil {
		resp["csrf_token"] = *s.CSRFToken
	}

	RespondJSON(w, status, resp)
}
