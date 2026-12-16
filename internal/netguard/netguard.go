// Package netguard implements the shared deny-by-default network policy for
// outbound targets dialed by ingestion and probes.
//
// It classifies the IP addresses and hostnames a control-plane process must
// never connect to: loopback, RFC1918, IPv6 ULA, link-local and cloud
// metadata, CGNAT, benchmarking, documentation and other reserved ranges.
// Hostnames that resolve only to blocked addresses are rejected too, and
// callers should dial the returned literal IPs (which ResolveAndCheck returns)
// so a second DNS answer cannot swap in a blocked address between check and
// connect.
//
// The package depends only on the standard library and deliberately knows
// nothing about tenants, trust classes or credentials. Trust never grants a
// private-address exemption; AllowPrivate exists for local tests only.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// Stable error sentinels. Callers may classify failures with errors.Is; error
// text is for humans and never carries credentials, only the host or IP.
var (
	ErrBlockedHost    = errors.New("netguard: blocked host")
	ErrBlockedAddress = errors.New("netguard: blocked address")
	ErrResolveFailed  = errors.New("netguard: resolve failed")
	ErrNoAddress      = errors.New("netguard: no usable address")
)

// Resolver resolves a hostname to textual addresses. *net.Resolver satisfies
// it and nil means net.DefaultResolver.
type Resolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// Dialer performs the underlying connection. *net.Dialer satisfies it and nil
// means &net.Dialer{}. DialContext in this package always hands the dialer a
// literal IP, never the original hostname.
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Config controls a Guard. The zero value is deny-by-default with the system
// resolver and dialer.
type Config struct {
	// AllowPrivate is a test-only escape hatch. It permits loopback, RFC1918,
	// CGNAT, IPv6 ULA, benchmarking, documentation and other reserved ranges.
	// It never permits link-local or cloud metadata addresses, multicast,
	// unspecified addresses, NAT64 or blocked hostnames. Production code must
	// leave it false; never wire it to an environment variable.
	AllowPrivate bool

	// Resolver resolves hostnames. nil uses net.DefaultResolver.
	Resolver Resolver

	// Dialer performs connections from DialContext. nil uses &net.Dialer{}.
	Dialer Dialer
}

// Guard applies one network policy. It is safe for concurrent use as long as
// its Resolver and Dialer are.
type Guard struct {
	cfg Config
}

// New builds a Guard from cfg. The zero Config is a valid deny-by-default
// guard, so &Guard{} is equivalent to New(Config{}).
func New(cfg Config) *Guard {
	return &Guard{cfg: cfg}
}

var defaultGuard = New(Config{})

// IsBlockedIP reports whether ip must not be dialed under the default policy.
// Invalid or empty addresses are blocked (deny by default).
func IsBlockedIP(ip net.IP) bool {
	addr, ok := addrFromIP(ip)
	if !ok {
		return true
	}
	return isAlwaysBlockedAddr(addr) || isPrivateOrReservedAddr(addr)
}

// CheckIP applies the default policy to ip.
func CheckIP(ip net.IP) error {
	return defaultGuard.CheckIP(ip)
}

// CheckHostname applies the default hostname policy to host.
func CheckHostname(host string) error {
	return defaultGuard.CheckHostname(host)
}

// ResolveAndCheck applies the default policy to host using resolver.
func ResolveAndCheck(ctx context.Context, resolver Resolver, host string) ([]net.IP, error) {
	return New(Config{Resolver: resolver}).ResolveAndCheck(ctx, host)
}

// IsBlocked reports whether err is a netguard policy refusal (blocked host or
// blocked address) rather than a transport failure.
func IsBlocked(err error) bool {
	return errors.Is(err, ErrBlockedHost) || errors.Is(err, ErrBlockedAddress)
}

// CheckIP applies this Guard's policy to ip. It never includes credentials in
// the returned error.
func (g *Guard) CheckIP(ip net.IP) error {
	addr, ok := addrFromIP(ip)
	if !ok {
		return fmt.Errorf("%w: invalid IP", ErrBlockedAddress)
	}
	if g.blocked(addr) {
		return fmt.Errorf("%w %s", ErrBlockedAddress, addr)
	}
	return nil
}

// CheckHostname applies this Guard's hostname policy. IP literals are not
// hostnames; callers check them with CheckIP or ResolveAndCheck.
func (g *Guard) CheckHostname(host string) error {
	host = normalizeHost(host)
	if host == "" {
		return fmt.Errorf("%w %q", ErrBlockedHost, host)
	}
	if _, ok := parseIP(host); ok {
		return nil
	}
	if isAlwaysBlockedHostname(host) || (!g.cfg.AllowPrivate && isDefaultBlockedHostname(host)) {
		return fmt.Errorf("%w %q", ErrBlockedHost, host)
	}
	return nil
}

// ResolveAndCheck resolves host once and returns only addresses allowed by
// this Guard. It returns ErrBlockedHost for a denied hostname, ErrResolveFailed
// when resolution fails, and ErrBlockedAddress when every resolved address is
// blocked. The returned literal IPs are what callers should dial; resolving
// again would reintroduce a check/connect race.
func (g *Guard) ResolveAndCheck(ctx context.Context, host string) ([]net.IP, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawHost := strings.TrimSpace(host)
	if rawHost == "" {
		return nil, fmt.Errorf("%w: empty host", ErrResolveFailed)
	}
	if addr, ok := parseIP(rawHost); ok {
		if g.blocked(addr) {
			return nil, fmt.Errorf("%w %s", ErrBlockedAddress, addr)
		}
		return []net.IP{net.IP(addr.AsSlice())}, nil
	}

	name := normalizeHost(rawHost)
	if err := g.CheckHostname(name); err != nil {
		return nil, err
	}

	resolver := g.cfg.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	raw, err := resolver.LookupHost(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrResolveFailed, name, err)
	}

	allowed := make([]net.IP, 0, len(raw))
	blocked := 0
	for _, value := range raw {
		addr, ok := parseIP(strings.TrimSpace(value))
		if !ok {
			continue
		}
		if g.blocked(addr) {
			blocked++
			continue
		}
		allowed = append(allowed, net.IP(addr.AsSlice()))
	}
	if len(allowed) > 0 {
		return allowed, nil
	}
	if blocked > 0 {
		return nil, fmt.Errorf("%w: no allowed addresses for %s", ErrBlockedAddress, name)
	}
	return nil, fmt.Errorf("%w: no usable addresses for %s", ErrResolveFailed, name)
}

// DialContext implements the shape net.Dialer and http.Transport expect. It
// resolves address once, drops blocked addresses, and dials only the returned
// literal IPs, keeping the caller's TLS/HTTP hostname handling intact.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("netguard: invalid dial address")
	}
	ips, err := g.ResolveAndCheck(ctx, host)
	if err != nil {
		return nil, err
	}

	dialer := g.cfg.Dialer
	if dialer == nil {
		dialer = &net.Dialer{}
	}
	var lastErr error
	for _, ip := range ips {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w for %s", ErrNoAddress, host)
	}
	return nil, lastErr
}

func (g *Guard) blocked(addr netip.Addr) bool {
	if isAlwaysBlockedAddr(addr) {
		return true
	}
	return !g.cfg.AllowPrivate && isPrivateOrReservedAddr(addr)
}

var (
	cgnatPrefix        = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkingPrefix = netip.MustParsePrefix("198.18.0.0/15")
	testNet1Prefix     = netip.MustParsePrefix("192.0.2.0/24")
	testNet2Prefix     = netip.MustParsePrefix("198.51.100.0/24")
	testNet3Prefix     = netip.MustParsePrefix("203.0.113.0/24")
	ietfPrefix         = netip.MustParsePrefix("192.0.0.0/24")
	reserved4Prefix    = netip.MustParsePrefix("240.0.0.0/4")
	thisNetPrefix      = netip.MustParsePrefix("0.0.0.0/8")
	siteLocal6Prefix   = netip.MustParsePrefix("fec0::/10")
	documentation6     = netip.MustParsePrefix("2001:db8::/32")
	nat64Prefix        = netip.MustParsePrefix("64:ff9b::/96")
)

// metadataAddrs are cloud metadata endpoints that stay blocked even for tests.
// 169.254.169.254/169.254.170.2 are also link-local; 100.100.100.200 is
// Alibaba Cloud's CGNAT metadata address and 168.63.129.16 is Azure's
// platform virtual IP.
var metadataAddrs = map[netip.Addr]struct{}{
	netip.MustParseAddr("169.254.169.254"): {},
	netip.MustParseAddr("169.254.170.2"):   {},
	netip.MustParseAddr("100.100.100.200"): {},
	netip.MustParseAddr("168.63.129.16"):   {},
}

// isAlwaysBlockedAddr covers ranges no caller may dial, even with
// AllowPrivate: metadata, link-local, multicast, unspecified, this-network and
// NAT64.
func isAlwaysBlockedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	if addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		if thisNetPrefix.Contains(addr) {
			return true
		}
		_, metadata := metadataAddrs[addr]
		return metadata
	}
	return nat64Prefix.Contains(addr)
}

// isPrivateOrReservedAddr covers loopback and non-public/reserved ranges that
// AllowPrivate may relax for local tests.
func isPrivateOrReservedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	if addr.IsLoopback() || addr.IsPrivate() {
		return true
	}
	if addr.Is4() {
		return cgnatPrefix.Contains(addr) ||
			benchmarkingPrefix.Contains(addr) ||
			ietfPrefix.Contains(addr) ||
			reserved4Prefix.Contains(addr) ||
			testNet1Prefix.Contains(addr) ||
			testNet2Prefix.Contains(addr) ||
			testNet3Prefix.Contains(addr)
	}
	return siteLocal6Prefix.Contains(addr) || documentation6.Contains(addr)
}

func addrFromIP(ip net.IP) (netip.Addr, bool) {
	if len(ip) == 0 {
		return netip.Addr{}, false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// parseIP parses an IP literal, strips an IPv6 zone and unmaps IPv4-mapped
// addresses so classification always sees the effective address family.
func parseIP(value string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.Trim(value, "[]"))
	if err != nil {
		return netip.Addr{}, false
	}
	if addr.Zone() != "" {
		addr = addr.WithZone("")
	}
	return addr.Unmap(), true
}

// Hostnames that are always denied, including under AllowPrivate. These are
// metadata services and container/cluster control endpoints, never ordinary
// test fixtures.
var alwaysBlockedHosts = map[string]struct{}{
	"metadata.google.internal":     {},
	"metadata.goog":                {},
	"instance-data":                {},
	"host.docker.internal":         {},
	"gateway.docker.internal":      {},
	"docker.for.mac.host.internal": {},
	"docker.for.win.localhost":     {},
	"kubernetes.default.svc":       {},
}

var alwaysBlockedSuffixes = []string{".svc.cluster.local"}

// Hostnames denied by the default policy but relaxable under AllowPrivate for
// local test fixtures.
var defaultBlockedHosts = map[string]struct{}{
	"localhost": {},
}

var defaultBlockedSuffixes = []string{".localhost", ".local", ".internal"}

func isAlwaysBlockedHostname(host string) bool {
	if _, ok := alwaysBlockedHosts[host]; ok {
		return true
	}
	return hasAnySuffix(host, alwaysBlockedSuffixes)
}

func isDefaultBlockedHostname(host string) bool {
	if isAlwaysBlockedHostname(host) {
		return true
	}
	if _, ok := defaultBlockedHosts[host]; ok {
		return true
	}
	return hasAnySuffix(host, defaultBlockedSuffixes)
}

func hasAnySuffix(host string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	host = strings.Trim(host, "[]")
	return strings.TrimSuffix(host, ".")
}

var (
	_ Resolver = (*net.Resolver)(nil)
	_ Dialer   = (*net.Dialer)(nil)
)
