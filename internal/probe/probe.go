// Package probe implements NodeHub's probe layers. It is deliberately
// independent of storage, transport and the data plane so the worker can
// schedule probes without importing unrelated packages.
//
// Results are observations, not mutations: callers persist them as-is.
// Credentials are never part of a Target, so a probe cannot leak them.
package probe

import (
	"context"
	"time"
)

// Probe levels mirror docs/DOMAIN-MODEL.md section 7.2.
const (
	LevelL0 = 0 // entry check: DNS/TCP/QUIC reachability (and handshake later)
	LevelL1 = 1 // small HTTP request through the proxy
	LevelL2 = 2 // exit IP, country, ASN, IP type, service reachability
	LevelL3 = 3 // TTFB, download throughput, QUIC/UDP checks
)

// Stable probe error codes. Callers persist these codes and must not parse
// ErrorMessage for classification; messages are for humans and may change.
const (
	ErrorCodeResolveFailed       = "resolve_failed"
	ErrorCodeTCPConnectFailed    = "tcp_connect_failed"
	ErrorCodeTimeout             = "timeout"
	ErrorCodeUnsupportedProtocol = "unsupported_protocol"
	// ErrorCodeUDPUnsupported marks a target whose protocol is not probed by
	// the L0 TCP check. It is a skip, not a quality failure: callers must not
	// feed it into tiering or scoring.
	ErrorCodeUDPUnsupported = "l0_udp_unsupported"
	// ErrorCodeIsolationRequired marks a T3/T4 target that the control-plane
	// worker must not dial until the outbound sandbox is available. It is a
	// skip, not a quality failure.
	ErrorCodeIsolationRequired = "isolation_required"
	// ErrorCodeBlockedAddress marks a target whose resolved address is
	// loopback, private, link-local, metadata, CGNAT or another non-public
	// range. It is a safety refusal, not a node-quality failure.
	ErrorCodeBlockedAddress = "blocked_address"
)

// Target is the minimal endpoint a probe needs. Credentials and other node
// parameters stay out of this type on purpose: L0 never needs them, and a
// probe that cannot see credentials cannot leak them.
type Target struct {
	NodeID   string
	Protocol string
	Server   string
	Port     int
}

// Result is one probe observation. LatencyMS is nil when no connection was
// established (including skipped probes); DurationMS is always the wall-clock
// time spent probing and is never negative.
type Result struct {
	Level        int
	OK           bool
	LatencyMS    *int
	DurationMS   int
	ErrorCode    string
	ErrorMessage string
	ProbedAt     time.Time
}

// Skipped reports whether the probe intentionally did not attempt the target
// (currently only UDP/QUIC protocols in L0). Skipped results are recorded but
// must not affect node quality.
func (r Result) Skipped() bool {
	return r.ErrorCode == ErrorCodeUDPUnsupported ||
		r.ErrorCode == ErrorCodeIsolationRequired ||
		r.ErrorCode == ErrorCodeBlockedAddress
}

// Prober runs one probe level for a target. Implementations must honor ctx
// cancellation and deadlines and must not return credential-bearing errors.
type Prober interface {
	Probe(ctx context.Context, target Target) Result
}
