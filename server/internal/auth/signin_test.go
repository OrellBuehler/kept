package auth_test

import (
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
)

func TestDownloadTokens(t *testing.T) {
	auth.ResetDownloadTokens()
	token := auth.IssueDownloadToken("u1", 1000)
	if !auth.ConsumeDownloadToken(token, "u1", 1001) {
		t.Error("a fresh token was refused")
	}
	if auth.ConsumeDownloadToken(token, "u1", 1002) {
		t.Error("a token worked twice")
	}
	token = auth.IssueDownloadToken("u1", 1000)
	if auth.ConsumeDownloadToken(token, "u2", 1001) {
		t.Error("another user's token was accepted")
	}
	token = auth.IssueDownloadToken("u1", 1000)
	if auth.ConsumeDownloadToken(token, "u1", 1000+auth.DownloadTokenTtlMs) {
		t.Error("an expired token was accepted")
	}
}

func TestPasswordChangeLimit(t *testing.T) {
	auth.PasswordChangeLimiter.Reset()
	for range auth.MaxFailuresPerUserIP {
		if err := auth.PasswordChangeLimiter.Acquire("u1", "-").Err(); err != nil {
			t.Fatal(err)
		}
	}
	err := auth.PasswordChangeLimiter.Acquire("u1", "-").Err()
	if err == nil || err.Error() != "Too many attempts, try again in 15 minutes." {
		t.Errorf("got %v", err)
	}
	if minutes, ok := auth.RetryAfterMinutes(err); !ok || minutes != 15 {
		t.Errorf("retry after %d, %t", minutes, ok)
	}
}

func TestPasswords(t *testing.T) {
	hash, err := auth.HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword("correct-horse-battery", hash) || auth.VerifyPassword("wrong-horse-battery", hash) {
		t.Error("the hash does not verify its password")
	}
	for _, bad := range []string{"", "x", "$argon2id$v=19$m=1,t=0,p=0$aaaa$aaaa"} {
		if auth.VerifyPassword("correct-horse-battery", bad) {
			t.Errorf("%q verified", bad)
		}
	}
}
