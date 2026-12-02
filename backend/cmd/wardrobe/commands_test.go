package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// fakeStore implements only the queries the operator CLI uses. The embedded
// interface panics on anything else, which is the point: a command reaching for
// a new query is a design change, not an accident.
type fakeStore struct {
	sqlc.Querier

	invitations []sqlc.Invitation
	users       []sqlc.User
	recoveries  []sqlc.AccountRecoveryToken

	// created captures the last CreateInvitation call.
	lastInvitation sqlc.CreateInvitationParams
}

// ptr builds the pointer a generated model uses for a nullable column, so a
// table-driven case can write ptr(now) instead of a NullTime literal.
func ptr[T any](v T) *T {
	return &v
}

func (f *fakeStore) CreateInvitation(ctx context.Context, arg sqlc.CreateInvitationParams) (sqlc.Invitation, error) {
	f.lastInvitation = arg

	inv := sqlc.Invitation{
		ID:        arg.ID,
		TokenHash: arg.TokenHash,
		Email:     arg.Email,
		ExpiresAt: arg.ExpiresAt,
	}
	f.invitations = append(f.invitations, inv)

	return inv, nil
}

func (f *fakeStore) GetInvitationByTokenHash(ctx context.Context, tokenHash string) (sqlc.Invitation, error) {
	for _, inv := range f.invitations {
		if inv.TokenHash == tokenHash {
			return inv, nil
		}
	}
	return sqlc.Invitation{}, sqlc.ErrNotFound
}

// RevokeInvitation mirrors the hand-written query, whose WHERE clause excludes
// rows that are already used or revoked: such a row reads as "not found".
func (f *fakeStore) RevokeInvitation(ctx context.Context, id uuid.UUID) (sqlc.Invitation, error) {
	for i, inv := range f.invitations {
		if inv.ID != id || inv.UsedAt != nil || inv.RevokedAt != nil {
			continue
		}
		revokedAt := time.Now().UTC()
		inv.RevokedAt = &revokedAt
		f.invitations[i] = inv
		return inv, nil
	}
	return sqlc.Invitation{}, sqlc.ErrNotFound
}

func (f *fakeStore) ListInvitations(ctx context.Context, limit int32) ([]sqlc.ListInvitationsRow, error) {
	var rows []sqlc.ListInvitationsRow

	for _, inv := range f.invitations {
		rows = append(rows, sqlc.ListInvitationsRow{
			ID:        inv.ID,
			Email:     inv.Email,
			ExpiresAt: inv.ExpiresAt,
			UsedAt:    inv.UsedAt,
			RevokedAt: inv.RevokedAt,
			CreatedBy: "cli",
			CreatedAt: inv.CreatedAt,
		})
	}

	if int32(len(rows)) > limit {
		rows = rows[:limit]
	}

	return rows, nil
}

func (f *fakeStore) GetUserByEmail(ctx context.Context, email string) (sqlc.User, error) {
	for _, u := range f.users {
		if u.Email == email {
			return u, nil
		}
	}
	return sqlc.User{}, sqlc.ErrNotFound
}

func (f *fakeStore) CreateRecoveryToken(ctx context.Context, arg sqlc.CreateRecoveryTokenParams) (sqlc.AccountRecoveryToken, error) {
	tok := sqlc.AccountRecoveryToken{
		ID:        arg.ID,
		UserID:    arg.UserID,
		TokenHash: arg.TokenHash,
		ExpiresAt: arg.ExpiresAt,
	}
	f.recoveries = append(f.recoveries, tok)

	return tok, nil
}

func newOperator(store sqlc.Querier, ttl time.Duration) *operator {
	return &operator{
		q:         store,
		baseURL:   "http://localhost:8080",
		inviteTTL: ttl,
	}
}

func TestCreateInvitationPrintsTokenOnceAndStoresHash(t *testing.T) {
	store := &fakeStore{}
	out := &bytes.Buffer{}
	op := newOperator(store, 72*time.Hour)

	err := createInvitation(context.Background(), op, out, createInvitationOptions{email: "  Alice@Example.COM "})
	if err != nil {
		t.Fatalf("createInvitation: %v", err)
	}

	printed := out.String()

	token := tokenFromLine(printed, "Token:")
	if token == "" {
		t.Fatal("no token line in output, the operator has nothing to hand over")
	}
	if len(token) != 64 {
		t.Errorf("token length = %d, want 64 hex characters", len(token))
	}
	if _, err := hex.DecodeString(token); err != nil {
		t.Errorf("token is not hex: %v", err)
	}

	if store.lastInvitation.TokenHash == token {
		t.Error("the plain token was stored instead of its hash")
	}
	if store.lastInvitation.TokenHash != auth.HashToken(token) {
		t.Error("stored hash does not match the printed token")
	}
	if strings.Contains(printed, store.lastInvitation.TokenHash) {
		t.Error("output leaks the stored token hash")
	}

	if store.lastInvitation.Email == nil || *store.lastInvitation.Email != "alice@example.com" {
		t.Errorf("stored e-mail = %+v, want the normalized address (the schema rejects anything that is not lower(btrim(email)))", store.lastInvitation.Email)
	}

	link := tokenFromLine(printed, "Register link:")
	if !strings.HasPrefix(link, "http://localhost:8080/register?invite=") {
		t.Errorf("register link = %q, want it to point at the web registration view", link)
	}
	if !strings.Contains(link, token) {
		t.Errorf("register link %q does not carry the printed token", link)
	}
}

func TestCreateInvitationWithoutEmailIsOpen(t *testing.T) {
	store := &fakeStore{}
	out := &bytes.Buffer{}
	op := newOperator(store, time.Hour)

	if err := createInvitation(context.Background(), op, out, createInvitationOptions{}); err != nil {
		t.Fatalf("createInvitation: %v", err)
	}

	if store.lastInvitation.Email != nil {
		t.Errorf("open invitation stored e-mail %q, want NULL", *store.lastInvitation.Email)
	}
	if !strings.Contains(out.String(), "(not bound to an e-mail)") {
		t.Errorf("output does not say the invitation is not bound:\n%s", out.String())
	}
}

func TestCreateInvitationAppliesConfiguredTTL(t *testing.T) {
	store := &fakeStore{}
	op := newOperator(store, 48*time.Hour)

	err := createInvitation(context.Background(), op, &bytes.Buffer{}, createInvitationOptions{})
	if err != nil {
		t.Fatalf("createInvitation: %v", err)
	}

	want := time.Now().Add(48 * time.Hour)
	if store.lastInvitation.ExpiresAt.Before(want.Add(-time.Minute)) || store.lastInvitation.ExpiresAt.After(want.Add(time.Minute)) {
		t.Errorf("expiry = %s, want about %s (INVITATION_DEFAULT_TTL)", store.lastInvitation.ExpiresAt, want)
	}
}

func TestCreateInvitationRejectsBadFlagsBeforeTouchingTheStore(t *testing.T) {
	cases := []struct {
		name string
		opts createInvitationOptions
	}{
		{"malformed e-mail", createInvitationOptions{email: "alice at example.com"}},
		{"two at signs", createInvitationOptions{email: "a@b@c.com"}},
		{"negative lifetime", createInvitationOptions{expires: -time.Hour}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			op := newOperator(store, time.Hour)

			err := createInvitation(context.Background(), op, &bytes.Buffer{}, tc.opts)
			if !errors.Is(err, errUsage) {
				t.Fatalf("err = %v, want a usage error", err)
			}
			if store.lastInvitation.TokenHash != "" {
				t.Error("a rejected command still wrote an invitation")
			}
		})
	}
}

func TestRevokeInvitationReportsWhyItCannotRevoke(t *testing.T) {
	now := time.Now().UTC()
	usedBy := uuid.New()
	revoked := uuid.New()

	for _, tc := range []struct {
		name        string
		token       string
		stored      sqlc.Invitation
		wantErr     bool
		wantInLog   string
		wantInErr   string
		wantRevoked bool
	}{
		{
			name:        "active invitation",
			token:       "active-token",
			stored:      sqlc.Invitation{ID: uuid.New(), TokenHash: auth.HashToken("active-token"), ExpiresAt: now.Add(time.Hour)},
			wantInLog:   "Revoked invitation",
			wantRevoked: true,
		},
		{
			name:      "unknown token",
			token:     "never-issued",
			stored:    sqlc.Invitation{ID: uuid.New(), TokenHash: auth.HashToken("some-other"), ExpiresAt: now.Add(time.Hour)},
			wantErr:   true,
			wantInErr: "no invitation matches",
		},
		{
			name:        "already revoked",
			token:       "revoked-token",
			stored:      sqlc.Invitation{ID: revoked, TokenHash: auth.HashToken("revoked-token"), ExpiresAt: now.Add(time.Hour), RevokedAt: ptr(now)},
			wantInLog:   "already revoked",
			wantRevoked: true,
		},
		{
			name:      "already used",
			token:     "used-token",
			stored:    sqlc.Invitation{ID: uuid.New(), TokenHash: auth.HashToken("used-token"), ExpiresAt: now.Add(time.Hour), UsedAt: ptr(now), UsedByUserID: &usedBy},
			wantErr:   true,
			wantInErr: "already used to register",
		},
		{
			name:      "expired",
			token:     "expired-token",
			stored:    sqlc.Invitation{ID: uuid.New(), TokenHash: auth.HashToken("expired-token"), ExpiresAt: now.Add(-time.Hour)},
			wantInLog: "already expired",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{invitations: []sqlc.Invitation{tc.stored}}
			out := &bytes.Buffer{}
			op := newOperator(store, time.Hour)

			err := revokeInvitation(context.Background(), op, out, tc.token)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("want an error, output was:\n%s", out.String())
				}
				if !strings.Contains(err.Error(), tc.wantInErr) {
					t.Errorf("err = %v, want it to explain %q", err, tc.wantInErr)
				}
			} else {
				if err != nil {
					t.Fatalf("revokeInvitation: %v", err)
				}
				if !strings.Contains(out.String(), tc.wantInLog) {
					t.Errorf("output = %q, want it to say %q", out.String(), tc.wantInLog)
				}
			}

			if tc.wantRevoked && store.invitations[0].RevokedAt == nil {
				t.Error("the row is not revoked although the command reported success")
			}
			if tc.name == "expired" && store.invitations[0].RevokedAt != nil {
				t.Error("an expired invitation was marked revoked, rewriting its history")
			}
		})
	}
}

func TestRevokeInvitationRequiresToken(t *testing.T) {
	op := newOperator(&fakeStore{}, time.Hour)

	for _, token := range []string{"", "   "} {
		if err := revokeInvitation(context.Background(), op, &bytes.Buffer{}, token); !errors.Is(err, errUsage) {
			t.Errorf("token %q: err = %v, want a usage error", token, err)
		}
	}
}

func TestListInvitationsLabelsStatusAndNeverPrintsHash(t *testing.T) {
	now := time.Now().UTC()
	secretHash := auth.HashToken("super-secret-token")

	store := &fakeStore{invitations: []sqlc.Invitation{
		{ID: uuid.New(), TokenHash: secretHash, Email: ptr("active@example.com"), ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now},
		{ID: uuid.New(), TokenHash: auth.HashToken("used"), ExpiresAt: now.Add(24 * time.Hour), UsedAt: ptr(now), CreatedAt: now},
		{ID: uuid.New(), TokenHash: auth.HashToken("revoked"), ExpiresAt: now.Add(24 * time.Hour), RevokedAt: ptr(now), CreatedAt: now},
		{ID: uuid.New(), TokenHash: auth.HashToken("expired"), ExpiresAt: now.Add(-time.Hour), CreatedAt: now},
	}}

	out := &bytes.Buffer{}
	op := newOperator(store, time.Hour)

	if err := listInvitations(context.Background(), op, out, invitationListLimit); err != nil {
		t.Fatalf("listInvitations: %v", err)
	}

	printed := out.String()
	for _, want := range []string{"active", "used", "revoked", "expired", "active@example.com"} {
		if !strings.Contains(printed, want) {
			t.Errorf("listing is missing %q:\n%s", want, printed)
		}
	}
	if strings.Contains(printed, secretHash) {
		t.Error("the listing printed a token hash; the query must not select it")
	}
	if strings.Contains(printed, "token_hash") {
		t.Errorf("the listing printed a column header for the secret:\n%s", printed)
	}
}

func TestListInvitationsRejectsNonPositiveLimit(t *testing.T) {
	op := newOperator(&fakeStore{}, time.Hour)

	if err := listInvitations(context.Background(), op, &bytes.Buffer{}, 0); !errors.Is(err, errUsage) {
		t.Errorf("err = %v, want a usage error", err)
	}
}

func TestListInvitationsOnEmptyDatabase(t *testing.T) {
	out := &bytes.Buffer{}
	op := newOperator(&fakeStore{}, time.Hour)

	if err := listInvitations(context.Background(), op, out, invitationListLimit); err != nil {
		t.Fatalf("listInvitations: %v", err)
	}
	if !strings.Contains(out.String(), "no invitations") {
		t.Errorf("output = %q, want a plain statement that there is nothing", out.String())
	}
}

func TestInvitationStatusOrdering(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	valid := &now

	for _, tc := range []struct {
		name string
		row  sqlc.ListInvitationsRow
		want string
	}{
		{"fresh", sqlc.ListInvitationsRow{ExpiresAt: now.Add(time.Hour)}, "active"},
		{"used before expiry", sqlc.ListInvitationsRow{ExpiresAt: now.Add(time.Hour), UsedAt: valid}, "used"},
		{"used and expired keeps used", sqlc.ListInvitationsRow{ExpiresAt: past, UsedAt: valid}, "used"},
		{"revoked", sqlc.ListInvitationsRow{ExpiresAt: now.Add(time.Hour), RevokedAt: valid}, "revoked"},
		{"revoked wins over expiry", sqlc.ListInvitationsRow{ExpiresAt: past, RevokedAt: valid}, "revoked"},
		{"expired", sqlc.ListInvitationsRow{ExpiresAt: past}, "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := invitationStatus(tc.row, now); got != tc.want {
				t.Errorf("invitationStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCreateRecoveryLinkForRegisteredUser(t *testing.T) {
	userID := uuid.New()
	store := &fakeStore{users: []sqlc.User{{ID: userID, Email: "alice@example.com", Status: "active"}}}
	out := &bytes.Buffer{}
	op := newOperator(store, 72*time.Hour)

	err := createRecoveryLink(context.Background(), op, out, "Alice@Example.com", 2*time.Hour)
	if err != nil {
		t.Fatalf("createRecoveryLink: %v", err)
	}

	if len(store.recoveries) != 1 {
		t.Fatalf("stored recovery tokens = %d, want 1", len(store.recoveries))
	}
	if store.recoveries[0].UserID != userID {
		t.Error("recovery token belongs to another user")
	}

	printed := out.String()
	link := tokenFromLine(printed, "Link:")
	if !strings.HasPrefix(link, "http://localhost:8080/recovery?token=") {
		t.Fatalf("link = %q, want the recovery view with the token", link)
	}

	plain := strings.TrimPrefix(link, "http://localhost:8080/recovery?token=")
	if plain == store.recoveries[0].TokenHash {
		t.Error("the plain recovery token was stored instead of its hash")
	}
	if auth.HashToken(plain) != store.recoveries[0].TokenHash {
		t.Error("stored hash does not match the link that was printed")
	}
	if strings.Contains(printed, store.recoveries[0].TokenHash) {
		t.Error("output leaks the stored recovery token hash")
	}
}

func TestCreateRecoveryLinkDefaultsToOneHour(t *testing.T) {
	store := &fakeStore{users: []sqlc.User{{ID: uuid.New(), Email: "alice@example.com", Status: "active"}}}
	op := newOperator(store, 72*time.Hour)

	if err := createRecoveryLink(context.Background(), op, &bytes.Buffer{}, "alice@example.com", 0); err != nil {
		t.Fatalf("createRecoveryLink: %v", err)
	}

	want := time.Now().Add(defaultRecoveryTTL)
	got := store.recoveries[0].ExpiresAt
	if got.Before(want.Add(-time.Minute)) || got.After(want.Add(time.Minute)) {
		t.Errorf("expiry = %s, want about %s (a recovery link must not live as long as an invitation)", got, want)
	}
}

// TestCreateRecoveryLinkWarnsAboutDisabledAccount covers the trap: a link that
// resets a password does not re-enable an account, so an operator who promises
// the person a working login has to be told the account is disabled.
func TestCreateRecoveryLinkWarnsAboutDisabledAccount(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    string
		wantWarns bool
	}{
		{"active account", "active", false},
		{"disabled account", "disabled", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{users: []sqlc.User{{ID: uuid.New(), Email: "alice@example.com", Status: tc.status}}}
			out := &bytes.Buffer{}
			op := newOperator(store, time.Hour)

			if err := createRecoveryLink(context.Background(), op, out, "alice@example.com", 0); err != nil {
				t.Fatalf("createRecoveryLink: %v", err)
			}

			warned := strings.Contains(out.String(), "cannot sign in even after resetting the password")
			if warned != tc.wantWarns {
				t.Errorf("warned = %v, want %v\noutput:\n%s", warned, tc.wantWarns, out.String())
			}
		})
	}
}

func TestCreateRecoveryLinkUnknownUserPointsAtInvite(t *testing.T) {
	store := &fakeStore{users: []sqlc.User{{ID: uuid.New(), Email: "someone@example.com"}}}
	op := newOperator(store, time.Hour)

	err := createRecoveryLink(context.Background(), op, &bytes.Buffer{}, "alice@example.com", 0)
	if err == nil {
		t.Fatal("want an error: recovery cannot create an account")
	}
	if !strings.Contains(err.Error(), "invite create") {
		t.Errorf("err = %v, want it to point the operator at `invite create`", err)
	}
	if len(store.recoveries) != 0 {
		t.Error("a recovery token was created for a non-existent user")
	}
}

func TestCreateRecoveryLinkRejectsBadInput(t *testing.T) {
	store := &fakeStore{users: []sqlc.User{{ID: uuid.New(), Email: "alice@example.com", Status: "active"}}}
	op := newOperator(store, time.Hour)

	for _, tc := range []struct{ name, email string }{
		{"missing e-mail", ""},
		{"malformed e-mail", "not-an-email"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := createRecoveryLink(context.Background(), op, &bytes.Buffer{}, tc.email, 0); !errors.Is(err, errUsage) {
				t.Errorf("err = %v, want a usage error", err)
			}
		})
	}

	if len(store.recoveries) != 0 {
		t.Error("rejected input still created a recovery token")
	}
}

func TestOneTimeLinkKeepsMountPathAndEncodesToken(t *testing.T) {
	for _, tc := range []struct{ name, base, want string }{
		{"plain", "http://localhost:8080", "http://localhost:8080/register?invite=tok"},
		{"trailing slash", "https://wardrobe.example.com/", "https://wardrobe.example.com/register?invite=tok"},
		{"mounted under a subpath", "https://example.com/wardrobe/", "https://example.com/wardrobe/register?invite=tok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := oneTimeLink(tc.base, "/register", "invite", "tok")
			if err != nil {
				t.Fatalf("oneTimeLink: %v", err)
			}
			if got != tc.want {
				t.Errorf("link = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOneTimeLinkRejectsUnusableBaseURL(t *testing.T) {
	for _, base := range []string{"", "   ", "localhost:8080", "ftp://example.com", "://nope"} {
		t.Run(fmt.Sprintf("base %q", base), func(t *testing.T) {
			if _, err := oneTimeLink(base, "/register", "invite", "tok"); !errors.Is(err, errUsage) {
				t.Errorf("err = %v, want a usage error explaining PUBLIC_BASE_URL", err)
			}
		})
	}
}

func TestResolveTTL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flag    time.Duration
		fall    time.Duration
		want    time.Duration
		wantErr bool
	}{
		{"flag wins", 3 * time.Hour, 72 * time.Hour, 3 * time.Hour, false},
		{"zero flag uses the default", 0, 72 * time.Hour, 72 * time.Hour, false},
		{"negative flag is rejected", -time.Hour, 72 * time.Hour, 0, true},
		{"no default to fall back on", 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveTTL(tc.flag, tc.fall)

			if tc.wantErr {
				if !errors.Is(err, errUsage) {
					t.Fatalf("err = %v, want a usage error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveTTL: %v", err)
			}
			if got != tc.want {
				t.Errorf("resolveTTL(%v, %v) = %v, want %v", tc.flag, tc.fall, got, tc.want)
			}
		})
	}
}

// tokenFromLine pulls the value after a "Key: value" style line so assertions do
// not depend on padding.
func tokenFromLine(output, prefix string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return strings.TrimSpace(strings.SplitN(strings.TrimSpace(line), prefix, 2)[1])
		}
	}
	return ""
}
