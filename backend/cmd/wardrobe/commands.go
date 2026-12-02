package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
)

const (
	// invitationListLimit and maxInvitationListLimit bound how many rows
	// `invite list` asks the database for: the listing is for a human reading a
	// terminal, not an export.
	invitationListLimit    = 50
	maxInvitationListLimit = 500

	// defaultRecoveryTTL is the lifetime of a recovery link when -expires is
	// omitted. It is intentionally short: a recovery link is a password
	// equivalent handed over an out-of-band channel.
	defaultRecoveryTTL = time.Hour
)

var errUsage = errors.New("usage error")

// operator holds the shared context for CLI commands: database access,
// base URL for link generation, and the default invitation TTL.
type operator struct {
	q       sqlc.Querier
	baseURL string
	inviteTTL time.Duration
}

type createInvitationOptions struct {
	email   string
	expires time.Duration
}

// createInvitation issues an invitation and prints its token. The token exists
// only in this output: the database stores just its hash.
func createInvitation(ctx context.Context, op *operator, out io.Writer, opts createInvitationOptions) error {
	ttl, err := resolveTTL(opts.expires, op.inviteTTL)
	if err != nil {
		return err
	}

	email, err := invitationEmail(opts.email)
	if err != nil {
		return err
	}

	inv, err := auth.CreateInvitation(ctx, op.q, email, ttl)
	if err != nil {
		return err
	}

	link, err := oneTimeLink(op.baseURL, "/register", "invite", inv.Token)
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "Invitation created. Only its hash is stored, so this is the only moment the token can be shown:")
	fmt.Fprintf(out, "  id:      %s\n", inv.ID)
	fmt.Fprintf(out, "  e-mail:  %s\n", describeEmail(inv.Email))
	fmt.Fprintf(out, "  expires: %s (%s)\n", inv.ExpiresAt.Format(time.RFC3339), ttl)
	fmt.Fprintln(out)
	fmt.Fprintf(out, "Register link: %s\n", link)
	fmt.Fprintf(out, "Token:         %s\n", inv.Token)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Send one of those over a channel the invited user already trusts.")

	return nil
}

// revokeInvitation invalidates an invitation by its token.
func revokeInvitation(ctx context.Context, op *operator, out io.Writer, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("%w: -token is required: it is the value `invite create` printed", errUsage)
	}

	// Read the invitation through the domain rule first, so the operator learns
	// *why* a token cannot be revoked instead of a bare "not found": the revoke
	// statement only matches rows that are neither used nor revoked.
	inv, err := auth.ValidateInvitation(ctx, op.q, token)
	switch {
	case errors.Is(err, auth.ErrInvitationNotFound):
		return errors.New("no invitation matches that token: it was never issued, it belongs to a used invitation whose record was removed, or it is not an invitation token")
	case errors.Is(err, auth.ErrInvitationRevoked):
		fmt.Fprintln(out, "Invitation is already revoked, nothing to do.")
		return nil
	case errors.Is(err, auth.ErrInvitationExpired):
		fmt.Fprintln(out, "Invitation has already expired, nothing to revoke.")
		return nil
	case errors.Is(err, auth.ErrInvitationUsed):
		return errors.New("invitation was already used to register an account; revoking it cannot undo that — disable or delete the account instead")
	case err != nil:
		return err
	}

	if err := auth.RevokeInvitation(ctx, op.q, inv.ID); err != nil {
		if errors.Is(err, auth.ErrInvitationNotFound) {
			return fmt.Errorf("invitation changed state between the check and the update, re-run the command: %w", err)
		}
		return err
	}

	fmt.Fprintf(out, "Revoked invitation %s (e-mail: %s, it was valid until %s)\n",
		inv.ID, describeEmail(inv.Email), inv.ExpiresAt.Format(time.RFC3339))

	return nil
}

// listInvitations prints recent invitations with a computed status. The token
// never appears: the query does not select its hash either.
func listInvitations(ctx context.Context, op *operator, out io.Writer, limit int64) error {
	if limit <= 0 {
		return fmt.Errorf("%w: -limit must be at least 1", errUsage)
	}
	if limit > maxInvitationListLimit {
		limit = maxInvitationListLimit
	}

	rows, err := op.q.ListInvitations(ctx, int32(limit))
	if err != nil {
		return err
	}

	if len(rows) == 0 {
		fmt.Fprintln(out, "This database has no invitations yet.")
		return nil
	}

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CREATED\tE-MAIL\tSTATUS\tEXPIRES\tINVITATION ID")

	now := time.Now()
	for _, row := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			row.CreatedAt.Format(time.RFC3339),
			describeEmail(row.Email),
			invitationStatus(row, now),
			row.ExpiresAt.Format(time.RFC3339),
			row.ID)
	}

	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Fprintf(out, "\nShowing %d most recent invitations. A token can only be revoked by its value, so use `invite create` output or the registration link to revoke a specific one.\n", len(rows))

	return nil
}

// createRecoveryLink issues a password recovery link for a registered user.
func createRecoveryLink(ctx context.Context, op *operator, out io.Writer, rawEmail string, expires time.Duration) error {
	email := auth.NormalizeEmail(rawEmail)
	if email == "" {
		return fmt.Errorf("%w: -email is required: the e-mail of the account being recovered", errUsage)
	}
	if err := auth.ValidateEmail(email); err != nil {
		return fmt.Errorf("%w: -email: %v", errUsage, err)
	}

	ttl, err := resolveTTL(expires, defaultRecoveryTTL)
	if err != nil {
		return err
	}

	user, err := op.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return fmt.Errorf("no account with e-mail %s: recovery only works for a registered user, to onboard a new person run `wardrobe invite create -email %s`", email, email)
		}
		return err
	}

	token, err := auth.CreateRecoveryToken(ctx, op.q, user.ID, ttl)
	if err != nil {
		return err
	}

	link, err := oneTimeLink(op.baseURL, "/recovery", "token", token)
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "Recovery link created. Only its hash is stored, so this is the only moment it can be shown:")
	fmt.Fprintf(out, "  account:     %s (%s)\n", user.Email, user.ID)
	fmt.Fprintf(out, "  valid for:   %s (until about %s)\n", ttl, time.Now().Add(ttl).Format(time.RFC3339))
	fmt.Fprintln(out)
	fmt.Fprintf(out, "Link:  %s\n", link)
	fmt.Fprintln(out, "The link is single use and signing in through it ends all existing sessions of the account.")
	fmt.Fprintln(out, "Earlier unused links for the same account stay valid until they expire; issue this one close to the moment you hand it over.")

	// Issuing the link is not the same as letting the person in: sign-in still
	// checks the account status. Say so instead of letting the operator promise
	// a login that will fail.
	if user.Status != "active" {
		fmt.Fprintf(out, "\nWarning: the account status is %q, so its owner cannot sign in even after resetting the password.\n", user.Status)
	}

	return nil
}

// resolveTTL applies the configured default when the flag was omitted and
// rejects nonsense so a typo cannot silently create a token that lives for
// 1e9 hours or already expired on arrival.
func resolveTTL(flagValue, fallback time.Duration) (time.Duration, error) {
	if flagValue == 0 {
		if fallback <= 0 {
			return 0, fmt.Errorf("%w: no lifetime given and the configured default is not usable", errUsage)
		}
		return fallback, nil
	}
	if flagValue < 0 {
		return 0, fmt.Errorf("%w: a lifetime must be positive, got %s", errUsage, flagValue)
	}
	return flagValue, nil
}

// invitationEmail normalizes the optional -email flag. An empty value means an
// open invitation: redeemable by whoever knows the token.
func invitationEmail(raw string) (*string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	normalized := auth.NormalizeEmail(raw)
	if err := auth.ValidateEmail(normalized); err != nil {
		return nil, fmt.Errorf("%w: -email: %v", errUsage, err)
	}

	return &normalized, nil
}

// oneTimeLink builds the web address that consumes a one-time token. The token
// travels in the query string because that is what register-view.ts and
// recovery-view.ts read; both strip it from the address bar on load.
func oneTimeLink(baseURL, route, param, token string) (string, error) {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return "", fmt.Errorf("%w: PUBLIC_BASE_URL is empty, cannot build a link", errUsage)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: PUBLIC_BASE_URL is not a valid URL: %v", errUsage, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("%w: PUBLIC_BASE_URL must be an absolute http(s) URL, got %q", errUsage, baseURL)
	}

	u.Path = path.Join(strings.TrimSuffix(u.Path, "/"), route)

	query := u.Query()
	query.Set(param, token)
	u.RawQuery = query.Encode()

	return u.String(), nil
}

// invitationStatus labels an invitation for the listing. The order matters: a
// used invitation keeps its used label after its expiry has passed, and a
// revoked one stays revoked even when it was also used before that.
func invitationStatus(row sqlc.ListInvitationsRow, now time.Time) string {
	switch {
	case row.UsedAt != nil:
		return "used"
	case row.RevokedAt != nil:
		return "revoked"
	case now.After(row.ExpiresAt):
		return "expired"
	default:
		return "active"
	}
}

func describeEmail(email *string) string {
	if email == nil || *email == "" {
		return "(not bound to an e-mail)"
	}
	return *email
}
