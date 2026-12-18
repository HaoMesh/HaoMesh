// Package embedded dials proxy nodes in-process through the mihomo Go library
// instead of spawning a mihomo child process per node. One Dialer wraps one
// parsed proxy adapter; its DialContext can be handed to any net/http
// Transport (or dialed directly) and goroutines dial concurrently without a
// shared selector/mixed-port lock.
package embedded

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/adapter"
	C "github.com/metacubex/mihomo/constant"

	"haomesh/internal/domain"
	"haomesh/internal/protocol"
)

// Dialer is one parsed proxy node that dials targets in-process.
type Dialer struct {
	proxy C.Proxy
	name  string
}

// New parses the node into a mihomo proxy adapter. The node must already
// carry its decrypted credentials (Method/UUID/Username/Password/Flow), the
// same shape protocol.RenderClashProxy expects for gateway configs.
func New(node *domain.Node, name string) (*Dialer, error) {
	if node == nil {
		return nil, fmt.Errorf("embedded: nil node")
	}
	if strings.TrimSpace(name) == "" {
		name = "node"
	}
	mapping, err := protocol.RenderClashProxy(node, name)
	if err != nil {
		return nil, fmt.Errorf("embedded: render proxy %q: %w", name, err)
	}
	proxy, err := adapter.ParseProxy(mapping)
	if err != nil {
		return nil, fmt.Errorf("embedded: parse proxy %q: %w", name, err)
	}
	return &Dialer{proxy: proxy, name: name}, nil
}

// Name returns the proxy name the adapter was parsed with.
func (d *Dialer) Name() string {
	if d == nil {
		return ""
	}
	return d.name
}

// NewThrough builds a Dialer for node whose outbound TCP connections are
// dialled through relay (a HK/SG/US landing node): mihomo's DialerForAPI
// makes the target adapter use the relay dialer for its transport.
func NewThrough(node *domain.Node, name string, relay *Dialer) (*Dialer, error) {
	if node == nil {
		return nil, fmt.Errorf("embedded: nil node")
	}
	if relay == nil || relay.proxy == nil {
		return nil, fmt.Errorf("embedded: nil relay dialer")
	}
	if strings.TrimSpace(name) == "" {
		name = "node"
	}
	mapping, err := protocol.RenderClashProxy(node, name)
	if err != nil {
		return nil, fmt.Errorf("embedded: render proxy %q: %w", name, err)
	}
	proxy, err := adapter.ParseProxy(mapping, adapter.WithDialerForAPI(relay))
	if err != nil {
		return nil, fmt.Errorf("embedded: parse proxy %q: %w", name, err)
	}
	return &Dialer{proxy: proxy, name: name}, nil
}

// ListenPacket implements constant.Dialer for use as a DialerForAPI. Embedded
// inspection only dials TCP; UDP is not supported.
func (d *Dialer) ListenPacket(context.Context, string, string, netip.AddrPort) (net.PacketConn, error) {
	return nil, fmt.Errorf("embedded: UDP is not supported by the embedded dialer")
}

// DialContext opens a TCP connection to addr (host:port) through the proxy.
// Domain names are passed to the proxy unresolved so the exit side performs
// DNS, which is what removes local DNS leakage.
func (d *Dialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if d == nil || d.proxy == nil {
		return nil, fmt.Errorf("embedded: dialer is not initialised")
	}
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, fmt.Errorf("embedded: unsupported network %q", network)
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("embedded: split address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("embedded: invalid port %q", portText)
	}
	metadata := &C.Metadata{
		NetWork: C.TCP,
		Host:    host,
		DstPort: uint16(port),
	}
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		metadata.DstIP = ip
		metadata.Host = ""
	}
	conn, err := d.proxy.DialContext(ctx, metadata)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// Close releases resources owned by the parsed adapter (for example a
// persistent transport or a multiplexed session).
func (d *Dialer) Close() error {
	if d == nil || d.proxy == nil {
		return nil
	}
	return d.proxy.Close()
}
