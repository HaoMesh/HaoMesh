package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"haomesh/internal/auth"
)

// loginProbeServer builds a Server with only the auth pieces the login handler
// needs before credential lookup, so throttle behavior is testable without a
// database. Requests deliberately stop at the credential stage (empty email or
// unknown user), which returns 401 without touching s.users.
func loginProbeServer(captchaBudget int) *Server {
	return &Server{
		loginLimiter:   auth.NewLimiter(),
		captchaLimiter: auth.NewLimiterWith(captchaBudget, auth.LimiterWindow),
		captcha:        auth.NewCaptchaService(),
	}
}

func postLogin(t *testing.T, s *Server, payload map[string]any) (int, string) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.50:4321"
	rec := httptest.NewRecorder()
	s.handleAuthLogin(rec, req)
	return rec.Code, rec.Body.String()
}

func wrongCaptchaAttempt(t *testing.T, s *Server, email string) (int, string) {
	t.Helper()
	challenge, err := s.captcha.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return postLogin(t, s, map[string]any{
		"email":       email,
		"password":    "correct-horse",
		"captchaId":   challenge.ID,
		"captchaCode": "WRONG",
	})
}

// TestCaptchaFailuresDoNotConsumeCredentialBudget pins the fix for the lockout
// where a few mistyped verification codes used up the password attempts and
// every later sign-in returned 429 even with a correct password.
func TestCaptchaFailuresDoNotConsumeCredentialBudget(t *testing.T) {
	s := loginProbeServer(20)
	const email = "admin@example.test"
	for i := range auth.LimiterMaxFailures {
		code, body := wrongCaptchaAttempt(t, s, email)
		if code != http.StatusBadRequest || !strings.Contains(body, "invalid_captcha") {
			t.Fatalf("attempt %d: status=%d body=%s, want 400 invalid_captcha", i+1, code, body)
		}
	}
	if ok, retry := s.loginLimiter.Allow("192.0.2.50|" + email); !ok {
		t.Fatalf("credential budget consumed by captcha typos (retry after %v)", retry)
	}

	// A correct verification code must still reach credential validation. An
	// empty email returns invalid_credentials before any user lookup, which
	// proves the captcha stage passed and the credential limiter allowed it.
	challenge, err := s.captcha.Generate()
	if err != nil {
		t.Fatal(err)
	}
	answer := s.captcha.PeekAnswerForTest(challenge.ID)
	code, body := postLogin(t, s, map[string]any{
		"email":       "",
		"password":    "correct-horse",
		"captchaId":   challenge.ID,
		"captchaCode": answer,
	})
	if code == http.StatusTooManyRequests {
		t.Fatalf("valid captcha still throttled after %d captcha typos: %s", auth.LimiterMaxFailures, body)
	}
	if code != http.StatusUnauthorized || !strings.Contains(body, "invalid_credentials") {
		t.Fatalf("status=%d body=%s, want 401 invalid_credentials", code, body)
	}
}

// TestCaptchaThrottleBoundsImageRetries checks the captcha budget still limits
// brute-forcing the image and reports a distinct error code.
func TestCaptchaThrottleBoundsImageRetries(t *testing.T) {
	s := loginProbeServer(3)
	const email = "a@example.test"
	for i := range 3 {
		code, body := wrongCaptchaAttempt(t, s, email)
		if code != http.StatusBadRequest {
			t.Fatalf("attempt %d: status=%d body=%s, want 400", i+1, code, body)
		}
	}
	code, body := wrongCaptchaAttempt(t, s, email)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "verification code attempts") {
		t.Fatalf("status=%d body=%s, want 429 verification code attempts", code, body)
	}
	if ok, _ := s.loginLimiter.Allow("192.0.2.50|" + email); !ok {
		t.Fatal("captcha lockout consumed the credential budget")
	}
}

// TestCredentialThrottleStillApplies keeps the original protection: repeated
// wrong passwords still lock the account+IP pair.
func TestCredentialThrottleStillApplies(t *testing.T) {
	s := loginProbeServer(100)
	const email = "a@example.test"
	attempt := func() (int, string) {
		challenge, err := s.captcha.Generate()
		if err != nil {
			t.Fatal(err)
		}
		return postLogin(t, s, map[string]any{
			"email":       email,
			"password":    "",
			"captchaId":   challenge.ID,
			"captchaCode": s.captcha.PeekAnswerForTest(challenge.ID),
		})
	}
	for i := range auth.LimiterMaxFailures {
		code, body := attempt()
		if code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status=%d body=%s, want 401", i+1, code, body)
		}
	}
	code, body := attempt()
	if code != http.StatusTooManyRequests || !strings.Contains(body, "failed sign-in attempts") {
		t.Fatalf("status=%d body=%s, want 429 failed sign-in attempts", code, body)
	}
}
