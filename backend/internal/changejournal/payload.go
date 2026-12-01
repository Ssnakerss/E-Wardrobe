package changejournal

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Payload readers for the domain appliers.
//
// A mutation payload reaches an applier as decoded JSON, so its values are the
// JSON types: string, float64, bool, nil, map[string]any, []any. A type assertion
// against any other Go type fails quietly and yields the zero value, which is how a
// category reference turned into uuid.Nil (a foreign-key failure that surfaced as a
// 500) and how an archive version turned into 1. These readers accept what JSON
// really carries and report whether the key was present, so an applier can tell
// "absent" from "zero" instead of storing a plausible-looking mistake.
//
// The extra cases (uuid.UUID, int, int64, json.Number) cover payloads built in Go
// before they are stored in the journal, which never pass through the JSON decoder.

// payloadValue returns the raw value stored under key and whether the key exists.
func payloadValue(payload map[string]any, key string) (any, bool) {
	if payload == nil {
		return nil, false
	}
	value, ok := payload[key]
	if !ok || value == nil {
		return nil, false
	}
	return value, true
}

// PayloadString reads a string field. A missing, null or non-string value is
// reported as absent so the caller can decide between "not sent" and "invalid".
func PayloadString(payload map[string]any, key string) (string, bool) {
	value, ok := payloadValue(payload, key)
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	return text, true
}

// PayloadUUID reads an identifier. JSON carries a UUID as a string; a payload built
// in Go may already hold the typed value.
func PayloadUUID(payload map[string]any, key string) (uuid.UUID, bool) {
	value, ok := payloadValue(payload, key)
	if !ok {
		return uuid.Nil, false
	}
	switch typed := value.(type) {
	case uuid.UUID:
		if typed == uuid.Nil {
			return uuid.Nil, false
		}
		return typed, true
	case string:
		parsed, err := uuid.Parse(strings.TrimSpace(typed))
		if err != nil || parsed == uuid.Nil {
			return uuid.Nil, false
		}
		return parsed, true
	default:
		return uuid.Nil, false
	}
}

// PayloadInt64 reads an integer. JSON numbers arrive as float64, a Go-built payload
// may hold any sized integer or json.Number, and the REST contract carries a price
// as a digit string, so all of those are accepted.
func PayloadInt64(payload map[string]any, key string) (int64, bool) {
	value, ok := payloadValue(payload, key)
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint8:
		return int64(typed), true
	case uint16:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		if typed > math.MaxInt64 {
			return 0, false
		}
		return int64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

// PayloadInt16 reads an integer that has to fit the smallint columns
// (purchase_year, condition_rating, preference_rating, sort_order). A value that
// does not fit is reported as absent, which lets the domain validation answer 422
// rather than storing a wrapped number.
func PayloadInt16(payload map[string]any, key string) (int16, bool) {
	number, ok := PayloadInt64(payload, key)
	if !ok || number > math.MaxInt16 || number < math.MinInt16 {
		return 0, false
	}
	return int16(number), true
}

// PayloadInt32 reads an integer that has to fit an integer column (photo
// width/height/size_bytes).
func PayloadInt32(payload map[string]any, key string) (int32, bool) {
	number, ok := PayloadInt64(payload, key)
	if !ok || number > math.MaxInt32 || number < math.MinInt32 {
		return 0, false
	}
	return int32(number), true
}

// PayloadDate reads a date-only value, the form last_worn_on is stored and synced
// in. A full RFC 3339 timestamp is accepted as well; a time component is dropped
// because the column is a date.
func PayloadDate(payload map[string]any, key string) (time.Time, bool) {
	text, ok := PayloadString(payload, key)
	if !ok {
		return time.Time{}, false
	}
	text = strings.TrimSpace(text)
	if parsed, err := time.Parse("2006-01-02", text); err == nil {
		return parsed, true
	}
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC), true
	}
	return time.Time{}, false
}

// BaseVersion resolves the stored version a non-create mutation was built on.
//
// The push protocol carries base_version as a field of the mutation and the sync
// layer turns it into EntityVersion = base_version + 1 before dispatch, so the
// version an applier has to guard on is EntityVersion - 1. Using EntityVersion as
// the guard was off by one, which made every pushed delete, archive or unarchive
// fail against a version that no row ever had. A payload that repeats base_version
// wins over the derived value. When neither is available the answer is 0 and the
// domain rejects the mutation instead of guessing which version was meant.
func BaseVersion(payload map[string]any, entityVersion int64) int64 {
	if version, ok := PayloadInt64(payload, "base_version"); ok && version > 0 {
		return version
	}
	if entityVersion > 1 {
		return entityVersion - 1
	}
	return 0
}
