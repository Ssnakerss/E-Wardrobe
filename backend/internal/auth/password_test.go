package auth

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Tests for pure functions: HashPassword, VerifyPassword, GenerateRandomHex, HashToken

func TestHashPassword_DifferentPasswords(t *testing.T) {
	h1, err := HashPassword("password1")
	require.NoError(t, err)
	require.NotEmpty(t, h1)
	require.Contains(t, h1, "$argon2id$")

	h2, err := HashPassword("password2")
	require.NoError(t, err)
	require.NotEmpty(t, h2)
	require.NotEqual(t, h1, h2)
}

func TestHashPassword_SamePasswordDifferentHashes(t *testing.T) {
	h1, err := HashPassword("longpassphrasetest")
	require.NoError(t, err)

	h2, err := HashPassword("longpassphrasetest!@")
	require.NoError(t, err)

	// Hashes should differ due to random salt
	require.NotEqual(t, h1, h2)
	t.Log(h1)
}

func TestHashPassword_VerifyCorrectPassword(t *testing.T) {
	pw := "12qwaszx!@"
	hash, err := HashPassword(pw)
	t.Log("-:", hash, ":-")
	require.NoError(t, err)
	b, err := VerifyPassword(pw, hash)
	require.NoError(t, err)
	require.True(t, b)
}

func TestHashPassword_VerifyWrongPassword(t *testing.T) {
	hash, err := HashPassword("correct-password")
	require.NoError(t, err)

	b, err := VerifyPassword("wrong-password", hash)
	require.NoError(t, err)
	require.False(t, b)

}

func TestHashPassword_VerifyEmptyHash(t *testing.T) {

	b, _ := VerifyPassword("any", "")

	require.False(t, b)

}

func TestHashPassword_VerifyGarbageHash(t *testing.T) {

	b, err := VerifyPassword("any", "invalid hash")
	require.Error(t, err)
	require.False(t, b)

}

func TestHashPassword_EmptyPassword(t *testing.T) {
	hash, err := HashPassword("")
	require.NoError(t, err)
	require.NotEmpty(t, hash)

	b, err := VerifyPassword("", hash)
	require.NoError(t, err)
	require.True(t, b)

	b, err = VerifyPassword("not-empty", hash)
	require.NoError(t, err)
	require.False(t, b)
}

func TestHashPassword_VeryShortPassword(t *testing.T) {
	hash, err := HashPassword("a")
	require.NoError(t, err)

	b, err := VerifyPassword("a", hash)
	require.NoError(t, err)
	require.True(t, b)

	b, err = VerifyPassword("ab", hash)
	require.NoError(t, err)
	require.False(t, b)

}

func TestHashPassword_LongPassword(t *testing.T) {
	longPw := ""
	for i := 0; i < 10000; i++ {
		longPw += "a"
	}

	hash, err := HashPassword(longPw)
	require.NoError(t, err)

	b, err := VerifyPassword(longPw, hash)
	require.NoError(t, err)
	require.True(t, b)

}

func TestGenerateRandomHex_DifferentEachTime(t *testing.T) {
	h1, err := GenerateRandomHex(32)
	require.NoError(t, err)
	require.Len(t, h1, 64) // 32 bytes = 64 hex chars

	h2, err := GenerateRandomHex(32)
	require.NoError(t, err)
	require.NotEqual(t, h1, h2)
}

func TestGenerateRandomHex_ByteCounts(t *testing.T) {
	for _, bc := range []int{1, 4, 16, 32, 64} {
		h, err := GenerateRandomHex(bc)
		require.NoError(t, err)
		require.Len(t, h, bc*2)
	}
}

func TestHashToken_Deterministic(t *testing.T) {
	token := "test-token-12345"
	h1 := HashToken(token)
	h2 := HashToken(token)
	require.Equal(t, h1, h2)
}

func TestHashToken_DifferentTokens(t *testing.T) {
	h1 := HashToken("token-a")
	h2 := HashToken("token-b")
	require.NotEqual(t, h1, h2)
}

func TestHashToken_ReturnsHex(t *testing.T) {
	h := HashToken("test")
	require.Len(t, h, 64) // SHA-256 = 32 bytes = 64 hex chars

	// Verify all chars are valid hex
	for _, c := range h {
		require.True(t, (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'), "unexpected char %c", c)
	}
}
