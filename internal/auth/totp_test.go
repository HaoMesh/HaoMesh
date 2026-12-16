package auth

import (
	"testing"
	"time"
)

func TestVerifyTOTPStepReturnsMatchedCounter(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0).UTC()
	counter := now.Unix() / totpPeriod
	code, err := generateTOTP(secret, uint64(counter))
	if err != nil {
		t.Fatal(err)
	}
	step, ok := VerifyTOTPStep(secret, code, now)
	if !ok || step != counter {
		t.Fatalf("current window: step=%d ok=%v, want %d true", step, ok, counter)
	}
	prevCode, err := generateTOTP(secret, uint64(counter-1))
	if err != nil {
		t.Fatal(err)
	}
	step, ok = VerifyTOTPStep(secret, prevCode, now)
	if !ok || step != counter-1 {
		t.Fatalf("previous window: step=%d ok=%v, want %d true", step, ok, counter-1)
	}
	if _, ok := VerifyTOTPStep(secret, "000000", now); ok && code != "000000" {
		t.Fatal("wrong TOTP code accepted")
	}
}
