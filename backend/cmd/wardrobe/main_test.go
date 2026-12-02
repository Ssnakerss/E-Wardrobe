package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunWithNoCommandPrintsUsageOnStderr(t *testing.T) {
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

	err := run(context.Background(), nil, stdout, stderr)

	if !errors.Is(err, errUsage) {
		t.Fatalf("err = %v, want a usage error", err)
	}
	if stdout.Len() > 0 {
		t.Errorf("usage text went to stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Usage: wardrobe") {
		t.Errorf("stderr = %q, want the usage text", stderr.String())
	}
	if code := exitCodeFor(err); code != 2 {
		t.Errorf("exit code = %d, want 2 so a script can tell a bad call from a failed operation", code)
	}
}

func TestRunWithUnknownCommand(t *testing.T) {
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

	err := run(context.Background(), []string{"invites"}, stdout, stderr)

	if !errors.Is(err, errUsage) {
		t.Fatalf("err = %v, want a usage error", err)
	}
	if !strings.Contains(err.Error(), `unknown command "invites"`) {
		t.Errorf("err = %v, want it to name the mistyped command", err)
	}
	if !strings.Contains(stderr.String(), "invite create") {
		t.Errorf("stderr = %q, want the command list so a typo is self-correcting", stderr.String())
	}
}

func TestRunHelpPrintsUsageOnStdoutAndSucceeds(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		t.Run(arg, func(t *testing.T) {
			stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

			if err := run(context.Background(), []string{arg}, stdout, stderr); err != nil {
				t.Fatalf("run(%q) = %v, want success", arg, err)
			}
			for _, want := range []string{"invite create", "invite revoke", "invite list", "recovery create", "DATABASE_URL"} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("help is missing %q:\n%s", want, stdout.String())
				}
			}
			if stderr.Len() > 0 {
				t.Errorf("help wrote to stderr: %q", stderr.String())
			}
		})
	}
}

func TestInviteAndRecoverySubcommandMistakes(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"invite without subcommand", []string{"invite"}, "create, revoke, list"},
		{"invite typo", []string{"invite", "creat"}, `unknown invite subcommand "creat"`},
		{"recovery without subcommand", []string{"recovery"}, "needs the subcommand create"},
		{"recovery typo", []string{"recovery", "reset"}, "needs the subcommand create"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

			err := run(context.Background(), tc.args, stdout, stderr)

			if !errors.Is(err, errUsage) {
				t.Fatalf("err = %v, want a usage error", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
			if stdout.Len() > 0 {
				t.Errorf("a broken command line wrote data to stdout: %q", stdout.String())
			}
		})
	}
}

// TestCommandLineIsValidatedBeforeTheDatabaseIsReached pins the order: a bad
// flag must fail with a flag error, and only a well formed command line gets as
// far as loading DATABASE_URL. Without this, a typo would surface as a confusing
// connection error.
func TestCommandLineIsValidatedBeforeTheDatabaseIsReached(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	t.Run("bad flag value", func(t *testing.T) {
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

		err := run(context.Background(), []string{"invite", "create", "-expires", "banana"}, stdout, stderr)

		if !errors.Is(err, errUsage) {
			t.Fatalf("err = %v, want a usage error", err)
		}
		if !strings.Contains(err.Error(), "-expires") {
			t.Errorf("err = %v, want it to name the offending flag", err)
		}
		if strings.Contains(err.Error(), "DATABASE_URL") {
			t.Errorf("a bad flag reached configuration instead of failing on the flag: %v", err)
		}
		if !strings.Contains(stderr.String(), "-expires") {
			t.Errorf("stderr = %q, want the flag set usage", stderr.String())
		}
	})

	t.Run("malformed positional argument", func(t *testing.T) {
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

		err := run(context.Background(), []string{"invite", "list", "surplus"}, stdout, stderr)

		if !errors.Is(err, errUsage) {
			t.Fatalf("err = %v, want a usage error", err)
		}
		if !strings.Contains(err.Error(), "unexpected argument") {
			t.Errorf("err = %v, want it to report the stray argument", err)
		}
	})

	t.Run("well formed command line reaches configuration", func(t *testing.T) {
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

		err := run(context.Background(), []string{"invite", "create", "-email", "alice@example.com", "-expires", "24h"}, stdout, stderr)

		if !errors.Is(err, errUsage) {
			t.Fatalf("err = %v, want a usage error about the missing DSN", err)
		}
		if !strings.Contains(err.Error(), "DATABASE_URL") {
			t.Errorf("err = %v, want DATABASE_URL to be named: the operator has to know what to set", err)
		}
	})
}

func TestInviteRevokeAcceptsBareToken(t *testing.T) {
	// The bare token must parse; with no DATABASE_URL the run stops at
	// configuration, which proves the positional argument was accepted.
	t.Setenv("DATABASE_URL", "")

	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

	err := run(context.Background(), []string{"invite", "revoke", "6f2a1b"}, stdout, stderr)

	if !errors.Is(err, errUsage) {
		t.Fatalf("err = %v, want a usage error about the missing DSN", err)
	}
	if strings.Contains(err.Error(), "unexpected argument") {
		t.Errorf("the bare token was treated as a stray argument: %v", err)
	}
	if !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Errorf("err = %v, want the run to get as far as configuration", err)
	}
}

func TestExitCodeForOrdinaryFailures(t *testing.T) {
	if code := exitCodeFor(errors.New("connection refused")); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if code := exitCodeFor(errUsage); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
}
