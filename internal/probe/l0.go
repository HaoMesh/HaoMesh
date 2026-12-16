package probe

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"nodehub/internal/netguard"
	"nodehub/internal/redact"
)

// DefaultL0Timeout bounds one L0 probe, including DNS resolution and every
// resolved-address attempt. It can be overridden through L0.Timeout.
const DefaultL0Timeout = 8 * time.Second

// tcpProtocols are the MVP protocols whose entry check is a TCP connection.
// The L0 check only proves the endpoint accepts a connection; protocol
// handshakes and proxied requests belong to later levels/adapters.
var tcpProtocols = map[string]struct{}{
	"http":   {},
	"https":  {},
	"socks5": {},
	"ss":     {},
	"vmess":  {},
	"vless":  {},
	"trojan": {},
	"anytls": {},
}

// udpProtocols cannot be judged from a TCP dial. L0 records a deterministic
// skip instead of guessing, so a QUIC/UDP node is never marked dead by mistake.
var udpProtocols = map[string]struct{}{
	"hysteria2": {},
	"tuic":      {},
}

// HostResolver resolves a hostname to addresses. *net.Resolver satisfies it;
// L0 defaults to net.DefaultResolver.
type HostResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// TCPDialer abstracts the TCP dial so tests and future adapters can inject
// timeouts, fake endpoints or instrumented connections. *net.Dialer satisfies
// it.
type TCPDialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// L0 performs the entry check described in docs/DOMAIN-MODEL.md (DNS/TCP).
// Zero values are usable: Timeout defaults to DefaultL0Timeout, Resolver to
// net.DefaultResolver and Dialer to &net.Dialer{}.
type L0 struct {
	Timeout      time.Duration
	Resolver     HostResolver
	Dialer       TCPDialer
	AllowPrivate bool
}

// Probe resolves the target, dials the first reachable resolved address over
// TCP, measures latency/duration and closes the connection immediately.
//
// Context cancellation and deadlines are honored for both DNS and dialing.
// UDP/QUIC protocols and unknown protocols return deterministic non-OK results
// without touching the network.
func (l *L0) Probe(ctx context.Context, target Target) Result {
	start := time.Now()
	probedAt := start.UTC()

	protocol := strings.ToLower(strings.TrimSpace(target.Protocol))
	if _, ok := udpProtocols[protocol]; ok {
		return failedResult(start, probedAt, ErrorCodeUDPUnsupported,
			"protocol "+protocol+" uses UDP/QUIC; L0 TCP check skipped")
	}
	if _, ok := tcpProtocols[protocol]; !ok {
		return failedResult(start, probedAt, ErrorCodeUnsupportedProtocol,
			"unsupported protocol "+strconv.Quote(protocol))
	}

	if ctx == nil {
		ctx = context.Background()
	}
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = DefaultL0Timeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := probeCtx.Err(); err != nil {
		return failedResult(start, probedAt, ErrorCodeTimeout, err.Error())
	}

	server := strings.TrimSpace(target.Server)
	if server == "" {
		return failedResult(start, probedAt, ErrorCodeResolveFailed, "empty server")
	}
	if target.Port < 1 || target.Port > 65535 {
		return failedResult(start, probedAt, ErrorCodeTCPConnectFailed,
			"invalid port "+strconv.Itoa(target.Port))
	}

	guard := netguard.New(netguard.Config{
		AllowPrivate: l.AllowPrivate,
		Resolver:     l.Resolver,
	})
	ips, err := guard.ResolveAndCheck(probeCtx, server)
	if err != nil {
		code := ErrorCodeResolveFailed
		if netguard.IsBlocked(err) {
			code = ErrorCodeBlockedAddress
		}
		if probeCtx.Err() != nil {
			code = ErrorCodeTimeout
		}
		return failedResult(start, probedAt, code, err.Error())
	}

	dialer := l.Dialer
	if dialer == nil {
		dialer = &net.Dialer{}
	}

	var lastErr error
	for _, ip := range ips {
		if err := probeCtx.Err(); err != nil {
			lastErr = err
			break
		}
		conn, err := dialer.DialContext(probeCtx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(target.Port)))
		if err != nil {
			lastErr = err
			if probeCtx.Err() != nil {
				break
			}
			continue
		}
		latency := elapsedMS(start)
		_ = conn.Close()
		return Result{
			Level:      LevelL0,
			OK:         true,
			LatencyMS:  &latency,
			DurationMS: elapsedMS(start),
			ProbedAt:   probedAt,
		}
	}

	code := ErrorCodeTCPConnectFailed
	message := "tcp connect failed"
	if lastErr != nil {
		message = lastErr.Error()
		if probeCtx.Err() != nil {
			code = ErrorCodeTimeout
		}
	}
	return failedResult(start, probedAt, code, message)
}

func failedResult(start, probedAt time.Time, code, message string) Result {
	return Result{
		Level:        LevelL0,
		OK:           false,
		DurationMS:   elapsedMS(start),
		ErrorCode:    code,
		ErrorMessage: sanitizeMessage(message),
		ProbedAt:     probedAt,
	}
}

func elapsedMS(start time.Time) int {
	ms := time.Since(start).Milliseconds()
	if ms < 0 {
		return 0
	}
	return int(ms)
}

// sanitizeMessage trims and truncates human-readable error text and removes
// URI userinfo, so credentials can never reach logs or probe_result. Targets
// carry no credentials, but wrapped dial errors are external input.
func sanitizeMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	message = redact.Userinfo(message)
	const maxLen = 300
	if len(message) > maxLen {
		message = message[:maxLen] + "..."
	}
	return message
}

var _ Prober = (*L0)(nil)
var _ HostResolver = (*net.Resolver)(nil)
var _ TCPDialer = (*net.Dialer)(nil)
