package domain

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// Node is the canonical proxy endpoint. Import/export formats are adapters
// around this model; they are never the source of truth.
type Node struct {
	Protocol  string            `json:"protocol"`
	Server    string            `json:"server"`
	Port      int               `json:"port"`
	Method    string            `json:"method,omitempty"`
	UUID      string            `json:"uuid,omitempty"`
	Password  string            `json:"password,omitempty"`
	Username  string            `json:"username,omitempty"`
	Flow      string            `json:"flow,omitempty"`
	Transport Transport         `json:"transport,omitempty"`
	Security  Security          `json:"security,omitempty"`
	Mux       Mux               `json:"mux,omitempty"`
	Extra     map[string]string `json:"extra,omitempty"`
}

type Transport struct {
	Type        string `json:"type,omitempty"`
	Path        string `json:"path,omitempty"`
	Host        string `json:"host,omitempty"`
	ServiceName string `json:"serviceName,omitempty"`
}

type Security struct {
	Type        string   `json:"type,omitempty"`
	SNI         string   `json:"sni,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	PublicKey   string   `json:"publicKey,omitempty"`
	ShortID     string   `json:"shortId,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Insecure    bool     `json:"insecure,omitempty"`
}

type Mux struct {
	Enabled    bool   `json:"enabled,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	MaxStreams int    `json:"maxStreams,omitempty"`
}

// Normalize makes identity-relevant fields canonical. It is safe to call
// repeatedly and must not drop unknown protocol parameters.
func (n *Node) Normalize() {
	n.Protocol = strings.ToLower(strings.TrimSpace(n.Protocol))
	if d, ok := Lookup(n.Protocol); ok {
		if n.Port == 0 {
			n.Port = d.DefaultPort
		}
		if n.Transport.Type == "" {
			n.Transport.Type = d.DefaultTransport
		}
		if n.Security.Type == "" {
			n.Security.Type = d.DefaultSecurity
		}
	}
	n.Server = normalizeHost(n.Server)
	n.Method = strings.ToLower(strings.TrimSpace(n.Method))
	n.UUID = strings.TrimSpace(n.UUID)
	n.Flow = strings.ToLower(strings.TrimSpace(n.Flow))
	n.Transport.Type = strings.ToLower(strings.TrimSpace(n.Transport.Type))
	n.Transport.Path = strings.TrimSpace(n.Transport.Path)
	n.Transport.Host = normalizeHost(n.Transport.Host)
	n.Transport.ServiceName = strings.TrimSpace(n.Transport.ServiceName)
	n.Security.Type = strings.ToLower(strings.TrimSpace(n.Security.Type))
	n.Security.SNI = normalizeHost(n.Security.SNI)
	n.Security.Fingerprint = strings.ToLower(strings.TrimSpace(n.Security.Fingerprint))
	n.Security.PublicKey = strings.TrimSpace(n.Security.PublicKey)
	n.Security.ShortID = strings.TrimSpace(n.Security.ShortID)
	n.Security.ALPN = normalizeALPN(n.Security.ALPN)
	n.Mux.Protocol = strings.ToLower(strings.TrimSpace(n.Mux.Protocol))
	if n.Extra == nil {
		n.Extra = map[string]string{}
	}
}

// Validate checks the minimum required fields for the protocol. It does not
// check reachability; that is the probe layer's job.
func (n *Node) Validate() error {
	n.Normalize()
	d, ok := Lookup(n.Protocol)
	if !ok {
		return fmt.Errorf("unsupported protocol %q", n.Protocol)
	}
	if n.Server == "" {
		return fmt.Errorf("%s: server is required", n.Protocol)
	}
	if n.Port < 1 || n.Port > 65535 {
		return fmt.Errorf("%s: port %d is out of range", n.Protocol, n.Port)
	}
	if d.RequiresMethod && n.Method == "" {
		return fmt.Errorf("%s: method is required", n.Protocol)
	}
	if d.RequiresUUID && n.UUID == "" {
		return fmt.Errorf("%s: uuid is required", n.Protocol)
	}
	if d.RequiresPassword && n.Password == "" {
		return fmt.Errorf("%s: password is required", n.Protocol)
	}
	return nil
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.TrimSuffix(h, ".")
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	return h
}

func normalizeALPN(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
