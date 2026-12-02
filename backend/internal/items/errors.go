package items

import (
	"errors"
	"fmt"
	"net/http"
)

// Sentinel errors the transport layer maps onto HTTP statuses. Expected outcomes
// (missing row, lost optimistic update, dangling category reference) must not
// reach the client as raw sqlc/pgx errors, or every one of them becomes a 500.
var (
	// ErrItemNotFound means the row is absent, soft-deleted, or owned by another
	// user. All three collapse into one error on purpose: telling them apart
	// leaks another account's data, and the client action is identical.
	ErrItemNotFound = errors.New("item not found")
	// ErrVersionConflict means base_version no longer matches the stored version,
	// so the caller has to re-read the item and replay its change.
	ErrVersionConflict = errors.New("item version conflict")
	// ErrInvalidCategory means the referenced category does not belong to the user.
	ErrInvalidCategory = errors.New("category not found")
)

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

// ValidationError returns a 422 validation error.
func ValidationError(message string) *AppError {
	return &AppError{
		Code:    "validation_failed",
		Message: message,
		Status:  http.StatusUnprocessableEntity,
	}
}

// ConflictError returns a 409 conflict error.
func ConflictError(message string) *AppError {
	return &AppError{
		Code:    "conflict",
		Message: message,
		Status:  http.StatusConflict,
	}
}
