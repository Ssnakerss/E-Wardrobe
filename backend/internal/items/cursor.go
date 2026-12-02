package items

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Cursor encodes the pagination position for cursor-based pagination.
// Format: <unix_milli>|<id>|<fingerprint>
// - unix_milli: updated_at as milliseconds since epoch for ordering
// - id: item UUID as tie-breaker for equal timestamps
// - fingerprint: hash of sort/filter params to detect invalid cursors
type Cursor struct {
	UpdatedAt   time.Time
	ID          uuid.UUID
	Fingerprint string
}

// Encode serializes the cursor to a URL-safe base64 string.
func (c Cursor) Encode() string {
	encodedID := strings.ReplaceAll(c.ID.String(), "-", "")
	raw := fmt.Sprintf("%d|%s|%s",
		cursorUnixMilli(c.UpdatedAt),
		encodedID,
		c.Fingerprint,
	)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// Decode parses a cursor string back into a Cursor struct.
func DecodeCursor(s string) (*Cursor, error) {
	if s == "" {
		return nil, nil
	}

	decoded, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor encoding: %w", err)
	}

	parts := strings.SplitN(string(decoded), "|", 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid cursor format: expected 3 parts")
	}

	timestamp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor timestamp: %w", err)
	}

	itemID, err := uuid.Parse(parts[1])
	if err != nil {
		return nil, fmt.Errorf("invalid cursor item_id: %w", err)
	}

	return &Cursor{
		UpdatedAt:   time.UnixMilli(timestamp).UTC(),
		ID:          itemID,
		Fingerprint: parts[2],
	}, nil
}

// unixMilli returns the cursor timestamp as milliseconds since epoch.
func cursorUnixMilli(t time.Time) int64 {
	return t.UnixNano() / 1e6
}

// NewCursor creates a cursor from an item and a fingerprint.
func NewCursor(item Item, fingerprint string) Cursor {
	return Cursor{
		UpdatedAt:   item.UpdatedAt,
		ID:          item.ID,
		Fingerprint: fingerprint,
	}
}

// Fingerprint generates a deterministic hash of sort and filter parameters.
// This is used to validate that the cursor was created with compatible params.
func Fingerprint(sortBy, sortOrder string, query, status, season *string) string {
	var q, s, sn string
	if query != nil {
		q = *query
	}
	if status != nil {
		s = *status
	}
	if season != nil {
		sn = *season
	}
	return fmt.Sprintf("%s:%s:%s:%s:%s", sortBy, sortOrder, q, s, sn)
}
