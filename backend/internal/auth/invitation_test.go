package auth

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// recordingQuerier implements only what CreateInvitation needs; the embedded
// interface panics if the code under test reaches for anything else.
type recordingQuerier struct {
	sqlc.Querier
	called sqlc.CreateInvitationParams
}

func (q *recordingQuerier) CreateInvitation(ctx context.Context, arg sqlc.CreateInvitationParams) (sqlc.Invitation, error) {
	q.called = arg

	return sqlc.Invitation{
		ID:        arg.ID,
		TokenHash: arg.TokenHash,
		Email:     arg.Email,
		ExpiresAt: arg.ExpiresAt,
	}, nil
}

func TestCreateInvitationReturnsPlainTokenOnce(t *testing.T) {
	q := &recordingQuerier{}
	email := "invitee@example.com"

	inv, err := CreateInvitation(context.Background(), q, &email, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}

	if inv.Token == "" {
		t.Fatal("plain token is empty: the invited user would get nothing to redeem")
	}

	if len(inv.Token) != 64 {
		t.Errorf("token length = %d, want 64 hex characters", len(inv.Token))
	}
	if _, err := hex.DecodeString(inv.Token); err != nil {
		t.Errorf("token is not hex: %v", err)
	}

	if q.called.TokenHash == inv.Token {
		t.Error("the plain token was stored instead of its hash")
	}
	if q.called.TokenHash != HashToken(inv.Token) {
		t.Error("stored hash does not match the returned token")
	}
	if q.called.Email == nil || *q.called.Email != email {
		t.Errorf("stored e-mail = %v, want %q", q.called.Email, email)
	}
}

func TestToInvitationDoesNotLeakToken(t *testing.T) {
	id := uuid.New()

	inv := toInvitation(sqlc.Invitation{
		ID:        id,
		TokenHash: HashToken(strings.Repeat("a", 64)),
		ExpiresAt: time.Now().Add(time.Hour),
	})

	if inv.ID != id {
		t.Errorf("ID = %s, want %s", inv.ID, id)
	}
	if inv.Token != "" {
		t.Errorf("Token = %q, want empty for stored rows", inv.Token)
	}
}
