// Command wardrobe is the operator CLI. It performs the identity operations that
// deliberately have no public HTTP endpoint: issuing an invitation, revoking
// one, and handing a recovery link to a user who can no longer sign in.
//
// Every action goes through the same domain functions the HTTP layer uses, so
// the CLI cannot drift away from the server's rules (token hashing, expiry,
// e-mail shape). It talks to PostgreSQL directly and reuses the server's
// configuration, so run it on the host that manages the deployment.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/config"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
)

// commandTimeout bounds one CLI run so an unreachable database fails instead of
// leaving an operator process hanging in a shell.
const commandTimeout = 30 * time.Second

// errUsage marks a mistake in the command line itself. It maps to exit status 2
// so scripts can tell "you called me wrong" apart from "the operation failed".
var errUsage = errors.New("usage")

// operator bundles what every command needs: a query interface over the
// database, plus the configuration pieces used to build the links it prints.
type operator struct {
	q sqlc.Querier

	// baseURL is PUBLIC_BASE_URL: the web app address embedded in the
	// registration and recovery links.
	baseURL string

	// inviteTTL is INVITATION_DEFAULT_TTL, used when -expires is omitted.
	inviteTTL time.Duration
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "wardrobe: %v\n", err)
		os.Exit(exitCodeFor(err))
	}
}

func exitCodeFor(err error) int {
	if errors.Is(err, errUsage) {
		return 2
	}
	return 1
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return fmt.Errorf("%w: no command given", errUsage)
	}

	switch args[0] {
	case "invite":
		return runInvite(ctx, args[1:], stdout, stderr)
	case "recovery":
		return runRecovery(ctx, args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	default:
		printUsage(stderr)
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `Usage: wardrobe <command> [flags]

Commands:
  invite create    Issue an invitation and print its token once
  invite revoke    Revoke an invitation by the token create printed
  invite list      Show recent invitations and their status
  recovery create  Print a one-time recovery link for a registered user
  help             Show this help

Environment (shared with the server):
  DATABASE_URL            required, the PostgreSQL DSN
  PUBLIC_BASE_URL         base URL used in the links it prints (default http://localhost:8080)
  INVITATION_DEFAULT_TTL  invitation lifetime when -expires is omitted (default 168h)
  LOG_LEVEL               debug, info, warn or error

Examples:
  wardrobe invite create -email alice@example.com -expires 72h
  wardrobe invite list
  wardrobe invite revoke -token 9f3c...
  wardrobe recovery create -email alice@example.com -expires 2h

Tokens are stored as hashes, so a printed token is the only copy that exists.
`)
}

func runInvite(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: invite needs a subcommand: create, revoke, list", errUsage)
	}

	sub, rest := args[0], args[1:]

	fs := flag.NewFlagSet("invite "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		email   string
		token   string
		expires time.Duration
		limit   int64
	)

	switch sub {
	case "create":
		fs.StringVar(&email, "email", "", "bind the invitation to this e-mail; omit it for an open invitation")
		fs.DurationVar(&expires, "expires", 0, "token lifetime as a Go duration (for example 72h); default INVITATION_DEFAULT_TTL")
	case "revoke":
		fs.StringVar(&token, "token", "", "the invitation token to revoke (may also be given as a single argument)")
	case "list":
		fs.Int64Var(&limit, "limit", invitationListLimit, "how many most recent invitations to show")
	default:
		return fmt.Errorf("%w: unknown invite subcommand %q (create, revoke, list)", errUsage, sub)
	}

	if err := fs.Parse(rest); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	// invite revoke accepts a bare token as the common short form; every other
	// subcommand takes no positional arguments.
	positional := fs.Args()
	if sub == "revoke" && token == "" && len(positional) == 1 {
		token = positional[0]
		positional = nil
	}
	if len(positional) > 0 {
		return fmt.Errorf("%w: unexpected argument %q", errUsage, positional[0])
	}

	return withDatabase(ctx, stderr, func(op *operator) error {
		switch sub {
		case "create":
			return createInvitation(ctx, op, stdout, createInvitationOptions{email: email, expires: expires})
		case "revoke":
			return revokeInvitation(ctx, op, stdout, token)
		default:
			return listInvitations(ctx, op, stdout, limit)
		}
	})
}

func runRecovery(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "create" {
		return fmt.Errorf("%w: recovery needs the subcommand create", errUsage)
	}

	fs := flag.NewFlagSet("recovery create", flag.ContinueOnError)
	fs.SetOutput(stderr)

	email := fs.String("email", "", "e-mail of the registered account that needs a new password")
	expires := fs.Duration("expires", 0, "link lifetime as a Go duration (for example 2h); default 1h")

	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", errUsage, fs.Arg(0))
	}

	return withDatabase(ctx, stderr, func(op *operator) error {
		return createRecoveryLink(ctx, op, stdout, *email, *expires)
	})
}

// withDatabase loads the shared configuration, opens a pool and hands the caller
// a querier built on it. The pool is always closed before returning.
func withDatabase(ctx context.Context, stderr io.Writer, fn func(*operator) error) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	pool, err := database.NewPool(ctx, cfg.DatabaseURL, newLogger(cfg.LogLevel, stderr))
	if err != nil {
		return err
	}
	defer pool.Close()

	return fn(&operator{
		q:         sqlc.New(pool),
		baseURL:   cfg.PublicBaseURL,
		inviteTTL: cfg.InvitationDefaultTTL,
	})
}

func newLogger(level string, w io.Writer) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(strings.TrimSpace(level))); err != nil {
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: lvl}))
}
