package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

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

// The nullable helpers turn a nil pointer into a JSON null. They exist because the
// response types deliberately do not use omitempty: a client that reads a field
// such as purchase_year or last_worn_on must be able to tell "this record has no
// value" from "the server forgot to return the field", and only an explicit null
// says the first one.
func optString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func optInt16(v *int16) any {
	if v == nil {
		return nil
	}
	return *v
}

func optInt32(v *int32) any {
	if v == nil {
		return nil
	}
	return *v
}

func optInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// optDate renders a date column as the plain calendar date the contract uses,
// without a time zone. A time.Time read from a DATE column carries no time of day,
// and an RFC 3339 stamp would suggest that it does.
func optDate(v *time.Time) any {
	if v == nil {
		return nil
	}
	return v.Format("2006-01-02")
}
