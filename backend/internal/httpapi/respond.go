package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
)

// readJSON decodes the request body into dst with strict mode:
// unknown JSON fields cause a decode error.
func readJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// jsonUnknownFieldError checks whether the error is caused by
// an unknown JSON field and returns a human-readable message.
func jsonUnknownFieldError(err error) string {
	var unmarshalTypeError *json.UnmarshalTypeError
	var syntaxError *json.SyntaxError
	var invalidUnmarshalError *json.InvalidUnmarshalError

	switch {
	case errors.As(err, &syntaxError):
		return "invalid JSON syntax"
	case errors.As(err, &unmarshalTypeError):
		return "invalid JSON value for field " + unmarshalTypeError.Field
	case errors.As(err, &invalidUnmarshalError):
		return "cannot decode into nil target"
	default:
		return "request body contains unknown fields"
	}
}

// RespondJSON writes a JSON response with the given status code.
func RespondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// RespondOK writes a 200 OK JSON response.
func RespondOK(w http.ResponseWriter, v any) {
	RespondJSON(w, http.StatusOK, v)
}

// RespondCreated writes a 201 Created JSON response.
func RespondCreated(w http.ResponseWriter, v any) {
	RespondJSON(w, http.StatusCreated, v)
}

// RespondNoContent writes a 204 No Content response.
func RespondNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// RespondError writes a standardized error response.
func RespondError(w http.ResponseWriter, err error) {
	WriteError(w, err)
}
