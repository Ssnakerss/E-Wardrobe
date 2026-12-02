package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// ErrorResponse represents a unified API error.
type ErrorResponse struct {
	Error struct {
		Code    string                 `json:"code"`
		Message string                 `json:"message"`
		Details map[string]interface{} `json:"details,omitempty"`
	} `json:"error"`
}

// AppError is an application-level error with a code and message.
type AppError struct {
	Code    string
	Message string
	Status  int
	Details map[string]interface{}
}

func (e *AppError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// NewAppError creates a new AppError with the given code, message and status.
func NewAppError(code string, message string, status int) *AppError {
	return &AppError{
		Code:    code,
		Message: message,
		Status:  status,
	}
}

// BadRequest returns a 400 bad request error.
func BadRequest(message string) *AppError {
	return NewAppError("bad_request", message, http.StatusBadRequest)
}

// Unauthorized returns a 401 unauthorized error.
func Unauthorized(message string) *AppError {
	return NewAppError("unauthorized", message, http.StatusUnauthorized)
}

// Forbidden returns a 403 forbidden error.
func Forbidden(message string) *AppError {
	return NewAppError("forbidden", message, http.StatusForbidden)
}

// NotFound returns a 404 not found error.
func NotFound(message string) *AppError {
	return NewAppError("not_found", message, http.StatusNotFound)
}

// Gone returns a 410 gone error, used for tokens that existed once and are no
// longer usable (expired, revoked or already used invitations/tokens).
func Gone(message string) *AppError {
	return NewAppError("gone", message, http.StatusGone)
}

// ValidationError returns a 422 validation error.
func ValidationError(message string) *AppError {
	return NewAppError("validation_failed", message, http.StatusUnprocessableEntity)
}

// Conflict returns a 409 conflict error.
func Conflict(message string) *AppError {
	return NewAppError("conflict", message, http.StatusConflict)
}

// InternalError returns a 500 error.
func InternalError(message string) *AppError {
	return NewAppError("internal_error", message, http.StatusInternalServerError)
}

// RateLimited returns a 429 too many requests error.
func RateLimited(message string) *AppError {
	return NewAppError("rate_limited", message, http.StatusTooManyRequests)
}

// CSRFExpired returns a 419 error for a missing or stale CSRF token. The web
// client reacts to this status by fetching a fresh token and repeating the
// request once, so it must stay distinct from 403.
func CSRFExpired(message string) *AppError {
	return NewAppError("csrf_token_expired", message, 419)
}

// WriteError writes an error as a JSON response.
//
// errors.As is used instead of a type switch: a transport error that a helper
// wrapped with %w must still be answered with the code and status it carries, and
// anything else is a server fault, so it gets the generic 500. Errors from the
// domain packages are converted to AppError by the handler that calls them, which
// keeps this function free of imports from the packages it serves.
func WriteError(w http.ResponseWriter, err error) {
	var appErr *AppError
	if !errors.As(err, &appErr) {
		appErr = &AppError{
			Code:    "internal_error",
			Message: "An unexpected error occurred",
			Status:  http.StatusInternalServerError,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(appErr.Status)

	resp := ErrorResponse{
		Error: struct {
			Code    string                 `json:"code"`
			Message string                 `json:"message"`
			Details map[string]interface{} `json:"details,omitempty"`
		}{
			Code:    appErr.Code,
			Message: appErr.Message,
			Details: appErr.Details,
		},
	}

	_ = json.NewEncoder(w).Encode(resp)
}
