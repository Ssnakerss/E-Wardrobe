package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/auth"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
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
	fmt.Println("  recovery create  Create a recovery link for a user")
	fmt.Println("  help             Show this help")
}

func handleInvite(args []string) {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "invite requires a subcommand: create, revoke\n")
		os.Exit(1)
	}

	subcmd := args[0]

	switch subcmd {
	case "create":
		handleInviteCreate(args[1:])
	case "revoke":
		handleInviteRevoke(args[1:])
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

	pool, err := database.NewPool(nil, *databaseURL, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	q := sqlc.New(pool)

	invitation, err := auth.CreateInvitation(nil, q, email, *expires)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create invitation: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Invitation created:\n")
	fmt.Printf("  Token: %s\n", invitation.Token)
	fmt.Printf("  Email: %v\n", invitation.Email)
	fmt.Printf("  Expires: %s\n", invitation.ExpiresAt.Format(time.RFC3339))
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

	if *token == "" {
		fmt.Fprintln(os.Stderr, "--token is required")
		os.Exit(1)
	}

	pool, err := database.NewPool(nil, *databaseURL, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	q := sqlc.New(pool)

	// Validate to get the invitation ID
	invitation, err := auth.ValidateInvitation(nil, q, *token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to validate invitation: %v\n", err)
		os.Exit(1)
	}

	err = auth.RevokeInvitation(nil, q, invitation.ID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to revoke invitation: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Invocation revoked: %s\n", uuid.Nil.String())
	fmt.Printf("  Token: %s\n", *token)
}

func handleRecovery(args []string) {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "recovery requires a subcommand: create\n")
		os.Exit(1)
	}

	subcmd := args[0]

	switch subcmd {
	case "create":
		// TODO: implement recovery token creation
		fmt.Println("Recovery create command placeholder")
	default:
		fmt.Fprintf(os.Stderr, "unknown recovery subcommand: %s\n", subcmd)
		os.Exit(1)
	}
}
