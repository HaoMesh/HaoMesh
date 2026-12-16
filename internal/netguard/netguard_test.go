package netguard

import (
	"context"
	"errors"
	"net"
	"testing"
)

type fakeResolver struct {
	addrs []string
	err   error
	calls int
}

func (r *fakeResolver) LookupHost(context.Context, string) ([]string, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	return r.addrs, nil
}

type recordingDialer struct {
	addrs []string
	err   error
}

func (d *recordingDialer) DialContext(_ context.Context, _ string, address string) (net.Conn, error) {
	d.addrs = append(d.addrs, address)
	if d.err != nil {
		return nil, d.err
	}
	return nil, errors.New("simulated dial failure")
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		// loopback
		"127.0.0.1", "127.255.255.254", "::1",
		// RFC1918
		"10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1",
		// link-local / metadata
		"169.254.1.1", "169.254.169.254", "169.254.170.2", "fe80::1",
		"100.100.100.200", "168.63.129.16",
		// CGNAT
		"100.64.0.1", "100.127.255.255",
		// unspecified / this-net
		"0.0.0.0", "0.1.2.3", "::",
		// multicast / reserved
		"224.0.0.1", "239.255.255.255", "240.0.0.1", "255.255.255.255", "ff02::1",
		// benchmarking / docs / IETF
		"198.18.0.1", "198.19.255.255", "192.0.0.1",
		"192.0.2.1", "198.51.100.1", "203.0.113.1", "2001:db8::1",
		// ULA / deprecated site-local
		"fc00::1", "fd12:3456::1", "fec0::1",
		// NAT64
		"64:ff9b::a00:1",
		// IPv4-mapped equivalents
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("bad test IP %q", raw)
		}
		if !IsBlockedIP(ip) {
			t.Errorf("IsBlockedIP(%s) = false, want true", raw)
		}
	}

	allowed := []string{
		"8.8.8.8", "1.1.1.1", "93.184.216.34",
		"172.32.0.1", "192.169.0.1", "100.128.0.1",
		"198.20.0.1", "203.0.114.1",
		"2606:4700:4700::1111", "2001:4860:4860::8888",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("bad test IP %q", raw)
		}
		if IsBlockedIP(ip) {
			t.Errorf("IsBlockedIP(%s) = true, want false", raw)
		}
	}

	if !IsBlockedIP(nil) {
		t.Error("IsBlockedIP(nil) = false, want true")
	}
	if !IsBlockedIP(net.IP{1, 2, 3}) {
		t.Error("IsBlockedIP(short slice) = false, want true")
	}
}

func TestCheckIP(t *testing.T) {
	if err := CheckIP(net.ParseIP("8.8.8.8")); err != nil {
		t.Fatalf("public IP rejected: %v", err)
	}
	err := CheckIP(net.ParseIP("127.0.0.1"))
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("loopback error = %v, want ErrBlockedAddress", err)
	}
}

func TestHostnamePolicy(t *testing.T) {
	defaultBlocked := []string{
		"localhost", "foo.localhost", "foo.local", "foo.internal",
		"metadata.google.internal", "metadata.goog", "instance-data",
		"host.docker.internal", "gateway.docker.internal",
		"docker.for.mac.host.internal", "docker.for.win.localhost",
		"kubernetes.default.svc", "api.svc.cluster.local",
	}
	for _, host := range defaultBlocked {
		if err := CheckHostname(host); !errors.Is(err, ErrBlockedHost) {
			t.Errorf("CheckHostname(%q) = %v, want ErrBlockedHost", host, err)
		}
	}
	for _, host := range []string{"example.com", "node.example.net", "8.8.8.8", "::1"} {
		if err := CheckHostname(host); err != nil {
			t.Errorf("CheckHostname(%q) = %v, want nil", host, err)
		}
	}

	allowPrivate := New(Config{AllowPrivate: true})
	for _, host := range []string{"localhost", "foo.localhost", "foo.local", "foo.internal"} {
		if err := allowPrivate.CheckHostname(host); err != nil {
			t.Errorf("AllowPrivate CheckHostname(%q) = %v, want nil", host, err)
		}
	}
	for _, host := range []string{
		"metadata.google.internal", "metadata.goog", "instance-data",
		"host.docker.internal", "kubernetes.default.svc", "api.svc.cluster.local",
	} {
		if err := allowPrivate.CheckHostname(host); !errors.Is(err, ErrBlockedHost) {
			t.Errorf("AllowPrivate CheckHostname(%q) = %v, want ErrBlockedHost", host, err)
		}
	}
}

func TestAllowPrivateSemantics(t *testing.T) {
	g := New(Config{AllowPrivate: true})
	allowed := []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1",
		"100.64.0.1", "198.18.0.1", "192.0.2.7", "192.0.0.1",
		"240.0.0.1", "fc00::1", "fec0::1", "::ffff:10.0.0.1",
	}
	for _, raw := range allowed {
		if err := g.CheckIP(net.ParseIP(raw)); err != nil {
			t.Errorf("AllowPrivate CheckIP(%s) = %v, want nil", raw, err)
		}
	}
	blocked := []string{
		"169.254.169.254", "169.254.1.1", "fe80::1",
		"100.100.100.200", "168.63.129.16",
		"224.0.0.1", "0.0.0.0", "::", "64:ff9b::a00:1",
		"::ffff:169.254.169.254",
	}
	for _, raw := range blocked {
		if err := g.CheckIP(net.ParseIP(raw)); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("AllowPrivate CheckIP(%s) = %v, want ErrBlockedAddress", raw, err)
		}
	}
}

func TestResolveAndCheckPrivateDNS(t *testing.T) {
	resolver := &fakeResolver{addrs: []string{"10.0.0.1", "192.168.1.1"}}
	_, err := ResolveAndCheck(context.Background(), resolver, "internal.example")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("default resolve error = %v, want ErrBlockedAddress", err)
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}

	g := New(Config{AllowPrivate: true, Resolver: resolver})
	ips, err := g.ResolveAndCheck(context.Background(), "internal.example")
	if err != nil {
		t.Fatalf("AllowPrivate resolve: %v", err)
	}
	if len(ips) != 2 {
		t.Fatalf("resolved %d addresses, want 2", len(ips))
	}
}

func TestResolveAndCheckRebindingFiltersBlocked(t *testing.T) {
	resolver := &fakeResolver{addrs: []string{"8.8.8.8", "127.0.0.1"}}
	ips, err := ResolveAndCheck(context.Background(), resolver, "mix.example")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(ips) != 1 || ips[0].String() != "8.8.8.8" {
		t.Fatalf("resolved = %v, want only 8.8.8.8", ips)
	}

	g := New(Config{AllowPrivate: true, Resolver: resolver})
	ips, err = g.ResolveAndCheck(context.Background(), "mix.example")
	if err != nil {
		t.Fatalf("AllowPrivate resolve: %v", err)
	}
	if len(ips) != 2 {
		t.Fatalf("AllowPrivate resolved = %v, want 2 addresses", ips)
	}
}

func TestResolveAndCheckRejectsMetadataHostnameBeforeDNS(t *testing.T) {
	resolver := &fakeResolver{addrs: []string{"127.0.0.1"}}
	for _, allowPrivate := range []bool{false, true} {
		g := New(Config{AllowPrivate: allowPrivate, Resolver: resolver})
		_, err := g.ResolveAndCheck(context.Background(), "metadata.google.internal")
		if !errors.Is(err, ErrBlockedHost) {
			t.Fatalf("AllowPrivate=%t error = %v, want ErrBlockedHost", allowPrivate, err)
		}
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 for a blocked hostname", resolver.calls)
	}
}

func TestResolveAndCheckLiteralSkipsDNSButChecksAddress(t *testing.T) {
	resolver := &fakeResolver{addrs: []string{"8.8.8.8"}}
	ips, err := ResolveAndCheck(context.Background(), resolver, "8.8.8.8")
	if err != nil {
		t.Fatalf("literal public IP: %v", err)
	}
	if len(ips) != 1 || ips[0].String() != "8.8.8.8" {
		t.Fatalf("ips = %v", ips)
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 for a literal IP", resolver.calls)
	}

	_, err = ResolveAndCheck(context.Background(), resolver, "169.254.169.254")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("metadata literal error = %v, want ErrBlockedAddress", err)
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 for a literal IP", resolver.calls)
	}
}

func TestResolveAndCheckResolverFailure(t *testing.T) {
	resolver := &fakeResolver{err: errors.New("no such host")}
	_, err := ResolveAndCheck(context.Background(), resolver, "missing.example")
	if !errors.Is(err, ErrResolveFailed) {
		t.Fatalf("error = %v, want ErrResolveFailed", err)
	}
}

func TestDialContextDialsOnlyAllowedLiterals(t *testing.T) {
	resolver := &fakeResolver{addrs: []string{"10.0.0.1", "8.8.8.8"}}
	dialer := &recordingDialer{}
	g := New(Config{Resolver: resolver, Dialer: dialer})
	_, err := g.DialContext(context.Background(), "tcp", "node.example:443")
	if err == nil {
		t.Fatal("expected simulated dial failure")
	}
	if len(dialer.addrs) != 1 || dialer.addrs[0] != "8.8.8.8:443" {
		t.Fatalf("dialed %v, want only 8.8.8.8:443", dialer.addrs)
	}
}

func TestDialContextRejectsBlockedLiteral(t *testing.T) {
	dialer := &recordingDialer{}
	g := New(Config{Dialer: dialer})
	_, err := g.DialContext(context.Background(), "tcp", "169.254.169.254:80")
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("error = %v, want ErrBlockedAddress", err)
	}
	if len(dialer.addrs) != 0 {
		t.Fatalf("dialer called with %v, want no attempts", dialer.addrs)
	}
}
