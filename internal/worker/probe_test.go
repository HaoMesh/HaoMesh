package worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"nodehub/internal/probe"
	"nodehub/internal/store"
	"nodehub/internal/tier"
)

func TestNextProbe(t *testing.T) {
	runner := &ProbeRunner{tierCfg: tier.DefaultConfig()}

	next, state := runner.nextProbe("probation", probe.Result{OK: true}, 0)
	if state != "pending" {
		t.Fatalf("success state = %q, want pending", state)
	}
	assertBetween(t, "success next", time.Until(next), 27*time.Minute, 33*time.Minute)

	next, state = runner.nextProbe("probation", probe.Result{ErrorCode: probe.ErrorCodeUDPUnsupported}, 3)
	if state != "pending" {
		t.Fatalf("skipped state = %q, want pending", state)
	}
	assertBetween(t, "skipped next", time.Until(next), 27*time.Minute, 33*time.Minute)

	next, state = runner.nextProbe("probation", probe.Result{ErrorCode: probe.ErrorCodeTCPConnectFailed}, 2)
	if state != "backoff" {
		t.Fatalf("failure state = %q, want backoff", state)
	}
	assertBetween(t, "failure next", time.Until(next), 1*time.Hour+48*time.Minute, 2*time.Hour+12*time.Minute)
}

func assertBetween(t *testing.T, label string, got, min, max time.Duration) {
	t.Helper()
	if got < min || got > max {
		t.Fatalf("%s = %s, want between %s and %s", label, got, min, max)
	}
}

func TestT3T4L0IsDelegatedToSandbox(t *testing.T) {
	runner := &ProbeRunner{}
	for _, trust := range []string{"T3", "T4"} {
		result := runner.probeL0(context.Background(), store.ProbeTarget{TrustClass: trust})
		if result.Level != probe.LevelL0 || !result.Skipped() {
			t.Fatalf("%s result = %+v, want skipped L0", trust, result)
		}
		if result.ErrorCode != probe.ErrorCodeIsolationRequired {
			t.Fatalf("%s code = %q", trust, result.ErrorCode)
		}
		if !strings.Contains(result.ErrorMessage, "outbound sandbox") {
			t.Fatalf("%s message = %q", trust, result.ErrorMessage)
		}
	}
}

func TestL1Eligibility(t *testing.T) {
	cases := []struct {
		name string
		l0   probe.Result
		want bool
	}{
		{"l0 ok", probe.Result{OK: true}, true},
		{"udp protocol skips tcp", probe.Result{ErrorCode: probe.ErrorCodeUDPUnsupported}, true},
		{"t3/t4 isolation stays in sandbox", probe.Result{ErrorCode: probe.ErrorCodeIsolationRequired}, false},
		{"blocked address", probe.Result{ErrorCode: probe.ErrorCodeBlockedAddress}, false},
		{"tcp connect failed", probe.Result{ErrorCode: probe.ErrorCodeTCPConnectFailed}, false},
	}
	for _, tc := range cases {
		if got := l1Eligible(tc.l0); got != tc.want {
			t.Fatalf("%s: l1Eligible = %t, want %t", tc.name, got, tc.want)
		}
	}
}
