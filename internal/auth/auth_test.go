package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$600000$") {
		t.Fatalf("unexpected format: %q", hash)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatal("correct password did not verify")
	}
	if VerifyPassword(hash, "wrong password") {
		t.Fatal("wrong password verified")
	}
}

func TestHashPasswordUsesFreshSalt(t *testing.T) {
	first, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	second, err := HashPassword("same password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password are identical; salt is not random")
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
	for _, encoded := range []string{
		"",
		"plaintext",
		"pbkdf2-sha256$not-a-number$c2FsdA$aGFzaA",
		"pbkdf2-sha256$1000$$aGFzaA",
		"md5$1$c2FsdA$aGFzaA",
	} {
		if VerifyPassword(encoded, "anything") {
			t.Fatalf("malformed hash %q verified", encoded)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name     string
		password string
		email    string
		wantErr  error
	}{
		{"valid", "long-enough-password", "admin@example.com", nil},
		{"short", "short", "admin@example.com", ErrPasswordTooShort},
		{"long", strings.Repeat("a", 201), "admin@example.com", ErrPasswordTooLong},
		{"same as email", "Admin@Example.com", "admin@example.com", ErrPasswordIsEmail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePassword(tc.password, tc.email); err != tc.wantErr {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestSessionTokenHashing(t *testing.T) {
	token, hash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if len(token) == 0 || len(hash) != 64 {
		t.Fatalf("unexpected token/hash lengths: %d/%d", len(token), len(hash))
	}
	if got := HashSessionToken(token); got != hash {
		t.Fatalf("hash mismatch: %s != %s", got, hash)
	}
	other, otherHash, err := NewSessionToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if other == token || otherHash == hash {
		t.Fatal("two session tokens are identical")
	}
}

func TestLimiterBlocksAfterMaxFailures(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	limiter := NewLimiter()
	limiter.now = func() time.Time { return now }

	if ok, _ := limiter.Allow("k"); !ok {
		t.Fatal("fresh key should be allowed")
	}
	for i := 0; i < LimiterMaxFailures; i++ {
		limiter.Fail("k")
	}
	ok, retry := limiter.Allow("k")
	if ok {
		t.Fatal("key should be blocked after max failures")
	}
	if retry <= 0 || retry > LimiterWindow {
		t.Fatalf("retry after = %v", retry)
	}

	now = now.Add(LimiterWindow)
	if ok, _ := limiter.Allow("k"); !ok {
		t.Fatal("key should be allowed after the window")
	}
}

func TestLimiterResetAndSweep(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	limiter := NewLimiter()
	limiter.now = func() time.Time { return now }

	for i := 0; i < LimiterMaxFailures; i++ {
		limiter.Fail("a")
	}
	limiter.Reset("a")
	if ok, _ := limiter.Allow("a"); !ok {
		t.Fatal("reset should clear the streak")
	}

	limiter.Fail("b")
	now = now.Add(LimiterWindow)
	limiter.Sweep()
	if ok, _ := limiter.Allow("b"); !ok {
		t.Fatal("sweep should drop expired entries")
	}
}
