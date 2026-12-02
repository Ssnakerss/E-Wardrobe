package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	command := os.Args[1]

	switch command {
	case "invite":
		handleInvite(os.Args[2:])
	case "recovery":
		handleRecovery(os.Args[2:])
	case "reconcile":
		handleReconcile(os.Args[2:])
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", command)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Usage: wardrobe <command> [arguments]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  invite create    Create a new invitation token")
	fmt.Println("  invite revoke    Revoke an existing invitation")
	fmt.Println("  invite list      List recent invitations")
	fmt.Println("  recovery create  Create a recovery link for a user")
	fmt.Println("  reconcile        Run photo storage reconciliation")
	fmt.Println("  help             Show this help")
}

func buildOperator(ctx context.Context, databaseURL string) (*operator, error) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	pool, err := database.NewPool(ctx, databaseURL, logger)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	// Ensure clean shutdown
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		pool.Close()
		os.Exit(0)
	}()

	return &operator{
		q:       sqlc.New(pool),
		baseURL: os.Getenv("PUBLIC_BASE_URL"),
		inviteTTL: 7 * 24 * time.Hour,
	}, nil
}

func handleReconcile(args []string) {
	fs := flag.NewFlagSet("reconcile", flag.ExitOnError)
	databaseURL := fs.String("db", os.Getenv("DATABASE_URL"), "Database connection string")
	storageDir := fs.String("storage", "./photos", "Photo storage directory")
	fs.Parse(args)

	if *databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL environment variable is required")
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	pool, err := database.NewPool(context.Background(), *databaseURL, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	store, err := storage.NewLocalPhotoStorage(*storageDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create storage: %v\n", err)
		os.Exit(1)
	}

	reconciler := storage.NewReconciler(pool, store)
	scanned, removed, errs := reconciler.Run(context.Background(), logger)
	fmt.Printf("Reconciliation: scanned=%d, removed=%d, errors=%d\n", scanned, removed, len(errs))
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  error: %v\n", e)
		}
		os.Exit(1)
	}
}

func handleInvite(args []string) {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "invite requires a subcommand: create, revoke, list\n")
		os.Exit(1)
	}

	subcmd := args[0]

	switch subcmd {
	case "create":
		handleInviteCreate(args[1:])
	case "revoke":
		handleInviteRevoke(args[1:])
	case "list":
		handleInviteList(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown invite subcommand: %s\n", subcmd)
		os.Exit(1)
	}
}

func handleInviteCreate(args []string) {
	fs := flag.NewFlagSet("invite create", flag.ExitOnError)
	email := fs.String("email", "", "Email to bind the invitation to")
	expires := fs.Duration("expires", 7*24*time.Hour, "Expiration duration")
	databaseURL := fs.String("db", os.Getenv("DATABASE_URL"), "Database connection string")
	fs.Parse(args)

	if *databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL environment variable is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	op, err := buildOperator(ctx, *databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if err := createInvitation(ctx, op, os.Stdout, createInvitationOptions{
		email:   *email,
		expires: *expires,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "invite create: %v\n", err)
		os.Exit(1)
	}
}

func handleInviteRevoke(args []string) {
	fs := flag.NewFlagSet("invite revoke", flag.ExitOnError)
	token := fs.String("token", "", "Invitation token to revoke")
	databaseURL := fs.String("db", os.Getenv("DATABASE_URL"), "Database connection string")
	fs.Parse(args)

	if *databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL environment variable is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	op, err := buildOperator(ctx, *databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if err := revokeInvitation(ctx, op, os.Stdout, *token); err != nil {
		fmt.Fprintf(os.Stderr, "invite revoke: %v\n", err)
		os.Exit(1)
	}
}

func handleInviteList(args []string) {
	fs := flag.NewFlagSet("invite list", flag.ExitOnError)
	limit := fs.Int64("limit", 50, "Maximum number of invitations to list")
	databaseURL := fs.String("db", os.Getenv("DATABASE_URL"), "Database connection string")
	fs.Parse(args)

	if *databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL environment variable is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	op, err := buildOperator(ctx, *databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if err := listInvitations(ctx, op, os.Stdout, *limit); err != nil {
		fmt.Fprintf(os.Stderr, "invite list: %v\n", err)
		os.Exit(1)
	}
}

func handleRecovery(args []string) {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "recovery requires a subcommand: create\n")
		os.Exit(1)
	}

	subcmd := args[0]

	switch subcmd {
	case "create":
		handleRecoveryCreate(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown recovery subcommand: %s\n", subcmd)
		os.Exit(1)
	}
}

func handleRecoveryCreate(args []string) {
	fs := flag.NewFlagSet("recovery create", flag.ExitOnError)
	email := fs.String("email", "", "Email of the user to create a recovery token for")
	expires := fs.Duration("expires", 1*time.Hour, "Token expiration duration")
	databaseURL := fs.String("db", os.Getenv("DATABASE_URL"), "Database connection string")
	fs.Parse(args)

	if *databaseURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL environment variable is required")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	op, err := buildOperator(ctx, *databaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect: %v\n", err)
		os.Exit(1)
	}

	if err := createRecoveryLink(ctx, op, os.Stdout, *email, *expires); err != nil {
		fmt.Fprintf(os.Stderr, "recovery create: %v\n", err)
		os.Exit(1)
	}
}
