package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func startTCPListener(t *testing.T) (host string, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address type %T", ln.Addr())
	}
	return addr.IP.String(), addr.Port
}

// stubResolver lets tests drive hostname resolution without touching DNS.
type stubResolver struct {
	addrs []string
	err   error
	calls int
}

func (s *stubResolver) LookupHost(context.Context, string) ([]string, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.addrs, nil
}

// recordingDialer records attempts and only performs the real dial for
// loopback, so multi-address preference can be tested without external I/O.
type recordingDialer struct {
	calls int
	addrs []string
	real  net.Dialer
}

func (d *recordingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.calls++
	d.addrs = append(d.addrs, address)
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if host != "127.0.0.1" {
		return nil, fmt.Errorf("simulated connect failure for %s", host)
	}
	return d.real.DialContext(ctx, network, address)
}

// blockingDialer simulates an endpoint that never completes the handshake.
type blockingDialer struct {
	calls int
}

func (d *blockingDialer) DialContext(ctx context.Context, _ string, _ string) (net.Conn, error) {
	d.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

func requireCode(t *testing.T, res Result, want string) {
	t.Helper()
	if res.ErrorCode != want {
		t.Fatalf("error code = %q, want %q (message %q)", res.ErrorCode, want, res.ErrorMessage)
	}
}

func checkNonNegative(t *testing.T, name string, value int) {
	t.Helper()
	if value < 0 {
		t.Fatalf("%s = %d, want >= 0", name, value)
	}
}

func TestL0ProbeTCPSuccess(t *testing.T) {
	host, port := startTCPListener(t)
	res := (&L0{AllowPrivate: true, Timeout: 2 * time.Second}).Probe(context.Background(), Target{
		NodeID: "node-1", Protocol: "vmess", Server: host, Port: port,
	})
	if !res.OK {
		t.Fatalf("OK = false, code = %q, message = %q", res.ErrorCode, res.ErrorMessage)
	}
	if res.Level != LevelL0 {
		t.Fatalf("Level = %d, want %d", res.Level, LevelL0)
	}
	if res.ErrorCode != "" || res.ErrorMessage != "" {
		t.Fatalf("unexpected error on success: %q / %q", res.ErrorCode, res.ErrorMessage)
	}
	if res.LatencyMS == nil {
		t.Fatal("LatencyMS is nil on success")
	}
	checkNonNegative(t, "LatencyMS", *res.LatencyMS)
	checkNonNegative(t, "DurationMS", res.DurationMS)
	if res.ProbedAt.IsZero() {
		t.Fatal("ProbedAt is zero")
	}
}

func TestL0ProbeIPLiteralSkipsDNS(t *testing.T) {
	host, port := startTCPListener(t)
	resolver := &stubResolver{err: errors.New("resolver must not be called for IP literals")}
	res := (&L0{AllowPrivate: true, Timeout: 2 * time.Second, Resolver: resolver}).Probe(context.Background(), Target{
		Protocol: "http", Server: host, Port: port,
	})
	if !res.OK {
		t.Fatalf("OK = false, code = %q, message = %q", res.ErrorCode, res.ErrorMessage)
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver called %d times for an IP literal, want 0", resolver.calls)
	}
}

func TestL0ProbeResolvedHostnamePrefersAddressesInOrder(t *testing.T) {
	host, port := startTCPListener(t)
	resolver := &stubResolver{addrs: []string{"192.0.2.7", host}}
	dialer := &recordingDialer{}
	res := (&L0{AllowPrivate: true, Timeout: 2 * time.Second, Resolver: resolver, Dialer: dialer}).Probe(context.Background(), Target{
		Protocol: "trojan", Server: "node.example", Port: port,
	})
	if !res.OK {
		t.Fatalf("OK = false, code = %q, message = %q", res.ErrorCode, res.ErrorMessage)
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
	if dialer.calls != 2 {
		t.Fatalf("dial attempts = %d, want 2 (%v)", dialer.calls, dialer.addrs)
	}
	if want := net.JoinHostPort("192.0.2.7", fmt.Sprint(port)); dialer.addrs[0] != want {
		t.Fatalf("first dial = %q, want %q", dialer.addrs[0], want)
	}
	if want := net.JoinHostPort(host, fmt.Sprint(port)); dialer.addrs[1] != want {
		t.Fatalf("second dial = %q, want %q", dialer.addrs[1], want)
	}
}

func TestL0ProbeClosedPortFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	host, port := ln.Addr().(*net.TCPAddr).IP.String(), ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	res := (&L0{AllowPrivate: true, Timeout: 2 * time.Second}).Probe(context.Background(), Target{
		Protocol: "socks5", Server: host, Port: port,
	})
	if res.OK {
		t.Fatal("OK = true for a closed port")
	}
	requireCode(t, res, ErrorCodeTCPConnectFailed)
	if res.LatencyMS != nil {
		t.Fatalf("LatencyMS = %d, want nil on failure", *res.LatencyMS)
	}
	checkNonNegative(t, "DurationMS", res.DurationMS)
	if res.ErrorMessage == "" {
		t.Fatal("ErrorMessage is empty")
	}
}

func TestL0ProbeResolveFailure(t *testing.T) {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("resolver disabled for test")
		},
	}
	res := (&L0{AllowPrivate: true, Timeout: 500 * time.Millisecond, Resolver: resolver}).Probe(context.Background(), Target{
		Protocol: "http", Server: "probe.invalid", Port: 80,
	})
	if res.OK {
		t.Fatal("OK = true for an unresolvable hostname")
	}
	requireCode(t, res, ErrorCodeResolveFailed)
	if res.LatencyMS != nil {
		t.Fatal("LatencyMS should be nil when resolution fails")
	}
	checkNonNegative(t, "DurationMS", res.DurationMS)
}

func TestL0ProbeContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	dialer := &blockingDialer{}
	res := (&L0{AllowPrivate: true, Timeout: time.Second, Dialer: dialer}).Probe(ctx, Target{
		Protocol: "vless", Server: "127.0.0.1", Port: 443,
	})
	if res.OK {
		t.Fatal("OK = true for a canceled context")
	}
	requireCode(t, res, ErrorCodeTimeout)
	if dialer.calls != 0 {
		t.Fatalf("dial attempts = %d, want 0 for a pre-canceled context", dialer.calls)
	}
}

func TestL0ProbeTimeout(t *testing.T) {
	dialer := &blockingDialer{}
	start := time.Now()
	res := (&L0{AllowPrivate: true, Timeout: 30 * time.Millisecond, Dialer: dialer}).Probe(context.Background(), Target{
		Protocol: "vmess", Server: "127.0.0.1", Port: 443,
	})
	if res.OK {
		t.Fatal("OK = true for a stalled dial")
	}
	requireCode(t, res, ErrorCodeTimeout)
	if dialer.calls != 1 {
		t.Fatalf("dial attempts = %d, want 1", dialer.calls)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("probe took %v, want it to honor the 30ms timeout", elapsed)
	}
	checkNonNegative(t, "DurationMS", res.DurationMS)
}

func TestL0ProbeUDPProtocolsSkipped(t *testing.T) {
	for _, protocol := range []string{"hysteria2", "tuic"} {
		t.Run(protocol, func(t *testing.T) {
			dialer := &blockingDialer{}
			l := &L0{AllowPrivate: true, Timeout: time.Second, Dialer: dialer}
			target := Target{Protocol: protocol, Server: "127.0.0.1", Port: 443}

			first := l.Probe(context.Background(), target)
			second := l.Probe(context.Background(), target)

			for _, res := range []Result{first, second} {
				if res.OK {
					t.Fatalf("%s: OK = true, want skipped", protocol)
				}
				requireCode(t, res, ErrorCodeUDPUnsupported)
				if !res.Skipped() {
					t.Fatalf("%s: Skipped() = false", protocol)
				}
				if res.LatencyMS != nil {
					t.Fatalf("%s: LatencyMS = %d, want nil", protocol, *res.LatencyMS)
				}
				checkNonNegative(t, "DurationMS", res.DurationMS)
			}
			if first.ErrorCode != second.ErrorCode || first.ErrorMessage != second.ErrorMessage {
				t.Fatalf("%s: skip result is not deterministic: %q/%q vs %q/%q",
					protocol, first.ErrorCode, first.ErrorMessage, second.ErrorCode, second.ErrorMessage)
			}
			if dialer.calls != 0 {
				t.Fatalf("%s: dial attempts = %d, want 0", protocol, dialer.calls)
			}
		})
	}
}

func TestL0ProbeUnsupportedProtocol(t *testing.T) {
	res := (&L0{AllowPrivate: true, Timeout: time.Second}).Probe(context.Background(), Target{
		Protocol: "gopher", Server: "127.0.0.1", Port: 70,
	})
	if res.OK {
		t.Fatal("OK = true for an unsupported protocol")
	}
	requireCode(t, res, ErrorCodeUnsupportedProtocol)
	if res.Skipped() {
		t.Fatal("Skipped() = true for an unsupported protocol")
	}
}

func TestL0ProbeInvalidTarget(t *testing.T) {
	cases := []struct {
		name   string
		target Target
		want   string
	}{
		{name: "empty server", target: Target{Protocol: "http", Port: 80}, want: ErrorCodeResolveFailed},
		{name: "port zero", target: Target{Protocol: "http", Server: "127.0.0.1", Port: 0}, want: ErrorCodeTCPConnectFailed},
		{name: "port too high", target: Target{Protocol: "http", Server: "127.0.0.1", Port: 70000}, want: ErrorCodeTCPConnectFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := (&L0{AllowPrivate: true, Timeout: time.Second}).Probe(context.Background(), tc.target)
			if res.OK {
				t.Fatal("OK = true for an invalid target")
			}
			requireCode(t, res, tc.want)
		})
	}
}

func TestSanitizeMessageRedactsUserinfo(t *testing.T) {
	cases := map[string]string{
		"dial http://user:secret@example.com:8080: refused": "dial http://***@example.com:8080: refused",
		"socks5://user:pass@host:1080/path":                 "socks5://***@host:1080/path",
		"no credentials here":                               "no credentials here",
		"   ":                                               "",
	}
	for input, want := range cases {
		if got := sanitizeMessage(input); got != want {
			t.Errorf("sanitizeMessage(%q) = %q, want %q", input, got, want)
		}
	}

	long := strings.Repeat("x", 400)
	if got := sanitizeMessage(long); len(got) > 303 || !strings.HasSuffix(got, "...") {
		t.Errorf("long message not truncated correctly: len=%d", len(got))
	}
}

func TestL0BlocksPrivateAndMetadataAddresses(t *testing.T) {
	dialer := &recordingDialer{}
	res := (&L0{
		Timeout:  time.Second,
		Resolver: &stubResolver{addrs: []string{"10.0.0.1", "169.254.169.254"}},
		Dialer:   dialer,
	}).Probe(context.Background(), Target{
		NodeID: "node-private", Protocol: "vless", Server: "private.example", Port: 443,
	})
	if res.ErrorCode != ErrorCodeBlockedAddress {
		t.Fatalf("code = %q, want %q", res.ErrorCode, ErrorCodeBlockedAddress)
	}
	if dialer.calls != 0 {
		t.Fatalf("dialer calls = %d, want 0", dialer.calls)
	}
}

func TestL0BlocksMetadataHostnameBeforeDNS(t *testing.T) {
	dialer := &recordingDialer{}
	resolver := &stubResolver{addrs: []string{"8.8.8.8"}}
	res := (&L0{
		AllowPrivate: true,
		Timeout:      time.Second,
		Resolver:     resolver,
		Dialer:       dialer,
	}).Probe(context.Background(), Target{
		NodeID: "node-metadata", Protocol: "vless", Server: "metadata.google.internal", Port: 80,
	})
	requireCode(t, res, ErrorCodeBlockedAddress)
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 for a blocked hostname", resolver.calls)
	}
	if dialer.calls != 0 {
		t.Fatalf("dialer calls = %d, want 0", dialer.calls)
	}
}

func TestL0BlocksPrivateLiteralWithoutResolving(t *testing.T) {
	dialer := &recordingDialer{}
	resolver := &stubResolver{addrs: []string{"8.8.8.8"}}
	res := (&L0{Timeout: time.Second, Resolver: resolver, Dialer: dialer}).Probe(context.Background(), Target{
		NodeID: "node-private-literal", Protocol: "http", Server: "10.0.0.1", Port: 80,
	})
	requireCode(t, res, ErrorCodeBlockedAddress)
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 for a literal IP", resolver.calls)
	}
	if dialer.calls != 0 {
		t.Fatalf("dialer calls = %d, want 0", dialer.calls)
	}
}

func TestResultSkipped(t *testing.T) {
	if !(Result{ErrorCode: ErrorCodeUDPUnsupported}).Skipped() {
		t.Fatal("UDP result should be skipped")
	}
	if !(Result{ErrorCode: ErrorCodeIsolationRequired}).Skipped() {
		t.Fatal("isolation result should be skipped")
	}
	if !(Result{ErrorCode: ErrorCodeBlockedAddress}).Skipped() {
		t.Fatal("blocked address result should be skipped")
	}
	if (Result{ErrorCode: ErrorCodeTCPConnectFailed}).Skipped() {
		t.Fatal("TCP failure should not be skipped")
	}
}
