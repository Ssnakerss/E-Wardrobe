package auth

import (
	"context"
	"fmt"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
)

// GetCSRFToken returns the CSRF token of the session identified by its raw
// session token (the value stored in the wardrobe_session cookie).
//
// Note: the lookup must go through the session token hash. Looking the session
// up by its UUID would never match, because sessions.token_hash stores the hash
// of the opaque token, not the session ID.
func GetCSRFToken(ctx context.Context, q sqlc.Querier, sessionToken string) (string, error) {
	s, err := q.GetSessionByTokenHash(ctx, HashToken(sessionToken))
	if err != nil {
		if err == sqlc.ErrNotFound {
			return "", ErrSessionExpired
		}
		return "", fmt.Errorf("get session: %w", err)
	}

	if s.CSRFTokenHash == nil {
		return "", fmt.Errorf("session does not have CSRF token")
	}

	return *s.CSRFTokenHash, nil
}
