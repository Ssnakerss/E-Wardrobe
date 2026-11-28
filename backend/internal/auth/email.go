package auth

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidEmail is returned when a value cannot be used as an account or
// invitation e-mail address.
var ErrInvalidEmail = errors.New("invalid e-mail address")

// NormalizeEmail lowercases and trims an address. It is not optional before a
// write: both users_email_normalized and invitations_email_normalized reject
// rows whose e-mail is not already lower(btrim(email)), so an unnormalized
// value fails deep inside the database with a constraint violation.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidateEmail reports whether an address is usable. It enforces the same shape
// the schema CHECK constraints rely on, so callers can answer 400/"invalid
// argument" instead of leaking a database error. Pass the value through
// NormalizeEmail first: an address that is not already normalized is rejected,
// because that is exactly the row the database refuses to store.
func ValidateEmail(email string) error {
	if email != NormalizeEmail(email) {
		return fmt.Errorf("%w: must be lower-case without surrounding spaces", ErrInvalidEmail)
	}
	if len(email) <= 3 {
		return fmt.Errorf("%w: must be longer than 3 characters", ErrInvalidEmail)
	}

	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return fmt.Errorf("%w: missing @", ErrInvalidEmail)
	}
	if strings.ContainsRune(domain, '@') {
		return fmt.Errorf("%w: more than one @", ErrInvalidEmail)
	}
	if local == "" {
		return fmt.Errorf("%w: empty local part", ErrInvalidEmail)
	}
	if domain == "" || !strings.Contains(domain, ".") {
		return fmt.Errorf("%w: domain must contain a dot", ErrInvalidEmail)
	}
	if strings.ContainsAny(email, " \t\r\n") {
		return fmt.Errorf("%w: must not contain whitespace", ErrInvalidEmail)
	}

	return nil
}
