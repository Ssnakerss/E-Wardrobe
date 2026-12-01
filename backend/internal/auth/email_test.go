package auth

import (
	"errors"
	"testing"
)

func TestNormalizeEmail(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Alice@Example.COM", "alice@example.com"},
		{"  alice@example.com  ", "alice@example.com"},
		{"\tAlice@Example.com\n", "alice@example.com"},
		{"", ""},
		{"ali ce@Example.com", "ali ce@example.com"},
	} {
		if got := NormalizeEmail(tc.in); got != tc.want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValidateEmailAcceptsUsableAddresses(t *testing.T) {
	for _, email := range []string{
		"alice@example.com",
		"a@b.co",
		"user.name+tag@sub.example.com",
		"ivan@модный-гардероб.рф",
	} {
		if err := ValidateEmail(email); err != nil {
			t.Errorf("ValidateEmail(%q) = %v, want it accepted", email, err)
		}
	}
}

func TestValidateEmailRejectsUnusableAddresses(t *testing.T) {
	for _, email := range []string{
		"",
		"a@b", // too short, and the users CHECK wants length > 3
		"@example.com",
		"alice.example.com",
		"a@b@example.com",
		"a@",
		"alice@exam_ple",
		"ali ce@example.com",
		"Alice@Example.com", // not normalized: the schema would reject this row
		" alice@example.com",
	} {
		err := ValidateEmail(email)
		if err == nil {
			t.Errorf("ValidateEmail(%q) = nil, want it rejected", email)
			continue
		}
		if !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("ValidateEmail(%q) = %v, want it to wrap ErrInvalidEmail", email, err)
		}
	}
}

// TestNormalizeThenValidateMatchesSchema documents why the two helpers are a
// pair: users_email_normalized and invitations_email_normalized only accept a
// row whose e-mail equals lower(btrim(email)), so the value that passes
// validation is the value the database can store.
func TestNormalizeThenValidateMatchesSchema(t *testing.T) {
	for _, raw := range []string{"  Alice@Example.COM  ", "bob@Example.COM\t"} {
		normalized := NormalizeEmail(raw)

		if err := ValidateEmail(raw); err == nil {
			t.Errorf("ValidateEmail(%q) accepted a value the schema rejects", raw)
		}
		if err := ValidateEmail(normalized); err != nil {
			t.Errorf("ValidateEmail(%q) = %v, want the normalized value accepted", normalized, err)
		}
	}
}
