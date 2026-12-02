package photos

import (
	"errors"
	"fmt"
	"net/http"
)

// Sentinel errors the transport layer maps onto HTTP statuses. As in the items
// package, an expected outcome must not travel to the client as a raw storage
// error, where it would be rendered as a 500.
var (
	// ErrPhotoNotFound means the photo row is absent, soft-deleted, or owned by
	// another user.
	ErrPhotoNotFound = errors.New("photo not found")
	// ErrItemNotFound means the item a photo is being attached to does not belong
	// to the user. The composite item_photos_item_fk constraint rejects it, and a
	// rejected reference reads as "not found" to avoid leaking other users' data.
	ErrItemNotFound = errors.New("item not found")
	// ErrVersionConflict means base_version no longer matches the stored version.
	ErrVersionConflict = errors.New("photo version conflict")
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
