package domain

import "sort"

// SupportLevel mirrors the status vocabulary used by docs/CAPABILITY-MATRIX.md.
type SupportLevel string

const (
	SupportDocumented SupportLevel = "DOC"
	SupportToVerify   SupportLevel = "TO-VERIFY"
	SupportVerified   SupportLevel = "VERIFIED"
	SupportGap        SupportLevel = "GAP"
	SupportDeferred   SupportLevel = "DEFER"
)

// Descriptor describes how a protocol is represented, imported/exported and
// supported by the data-plane engines. Protocols are data, not code paths.
type Descriptor struct {
	ID               string
	Family           string
	DisplayName      string
	URISchemes       []string
	MihomoType       string
	SingBoxType      string
	MihomoSupport    SupportLevel
	SingBoxSupport   SupportLevel
	MVP              bool
	DefaultPort      int
	DefaultTransport string
	DefaultSecurity  string
	RequiresMethod   bool
	RequiresUUID     bool
	RequiresPassword bool
}

var protocolDescriptors = map[string]Descriptor{
	"http": {
		ID: "http", Family: "http", DisplayName: "HTTP proxy",
		URISchemes: []string{"http"}, MihomoType: "http", SingBoxType: "http",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 80,
	},
	"https": {
		ID: "https", Family: "http", DisplayName: "HTTPS proxy",
		URISchemes: []string{"https"}, MihomoType: "http", SingBoxType: "http",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultSecurity: "tls",
	},
	"socks5": {
		ID: "socks5", Family: "socks", DisplayName: "SOCKS5",
		URISchemes: []string{"socks5", "socks5h", "socks"}, MihomoType: "socks5", SingBoxType: "socks",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 1080,
	},
	"ss": {
		ID: "ss", Family: "shadowsocks", DisplayName: "Shadowsocks",
		URISchemes: []string{"ss"}, MihomoType: "ss", SingBoxType: "shadowsocks",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 8388, RequiresMethod: true, RequiresPassword: true,
	},
	"vmess": {
		ID: "vmess", Family: "vmess", DisplayName: "VMess",
		URISchemes: []string{"vmess"}, MihomoType: "vmess", SingBoxType: "vmess",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultTransport: "tcp", DefaultSecurity: "none",
		RequiresUUID: true,
	},
	"vless": {
		ID: "vless", Family: "vless", DisplayName: "VLESS",
		URISchemes: []string{"vless"}, MihomoType: "vless", SingBoxType: "vless",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultTransport: "tcp", DefaultSecurity: "none",
		RequiresUUID: true,
	},
	"trojan": {
		ID: "trojan", Family: "trojan", DisplayName: "Trojan",
		URISchemes: []string{"trojan"}, MihomoType: "trojan", SingBoxType: "trojan",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultTransport: "tcp", DefaultSecurity: "tls",
		RequiresPassword: true,
	},
	"hysteria2": {
		ID: "hysteria2", Family: "hysteria", DisplayName: "Hysteria2",
		URISchemes: []string{"hysteria2", "hy2"}, MihomoType: "hysteria2", SingBoxType: "hysteria2",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultSecurity: "tls",
		RequiresPassword: true,
	},
	"tuic": {
		ID: "tuic", Family: "tuic", DisplayName: "TUIC",
		URISchemes: []string{"tuic"}, MihomoType: "tuic", SingBoxType: "tuic",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		MVP: true, DefaultPort: 443, DefaultSecurity: "tls",
		RequiresUUID: true, RequiresPassword: true,
	},
	"anytls": {
		ID: "anytls", Family: "anytls", DisplayName: "AnyTLS",
		URISchemes: []string{"anytls"}, MihomoType: "anytls", SingBoxType: "anytls",
		MihomoSupport: SupportToVerify, SingBoxSupport: SupportToVerify,
		MVP: true, DefaultPort: 443, DefaultSecurity: "tls",
		RequiresPassword: true,
	},

	// Deferred protocols are registered so unknown-protocol handling stays
	// uniform, but they are not part of the P1 codec scope.
	"socks4": {
		ID: "socks4", Family: "socks", DisplayName: "SOCKS4",
		URISchemes: []string{"socks4"}, MihomoType: "socks5", SingBoxType: "",
		MihomoSupport: SupportToVerify, SingBoxSupport: SupportToVerify,
		DefaultPort: 1080,
	},
	"ssr": {
		ID: "ssr", Family: "shadowsocks", DisplayName: "ShadowsocksR",
		URISchemes: []string{"ssr"}, MihomoType: "ssr", SingBoxType: "",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportGap,
		DefaultPort: 8388, RequiresMethod: true, RequiresPassword: true,
	},
	"hysteria": {
		ID: "hysteria", Family: "hysteria", DisplayName: "Hysteria v1",
		URISchemes: []string{"hysteria"}, MihomoType: "hysteria", SingBoxType: "hysteria",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		DefaultPort: 443, DefaultSecurity: "tls", RequiresPassword: true,
	},
	"snell": {
		ID: "snell", Family: "snell", DisplayName: "Snell",
		URISchemes: []string{"snell"}, MihomoType: "snell", SingBoxType: "",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportToVerify,
		DefaultPort: 443, RequiresPassword: true,
	},
	"wireguard": {
		ID: "wireguard", Family: "wireguard", DisplayName: "WireGuard",
		URISchemes: []string{"wireguard"}, MihomoType: "wireguard", SingBoxType: "wireguard",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		DefaultPort: 51820,
	},
	"ssh": {
		ID: "ssh", Family: "ssh", DisplayName: "SSH",
		URISchemes: []string{"ssh"}, MihomoType: "ssh", SingBoxType: "ssh",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportDocumented,
		DefaultPort: 22, RequiresPassword: true,
	},
	"naive": {
		ID: "naive", Family: "naive", DisplayName: "NaiveProxy",
		URISchemes: []string{"naive+https", "naive+quic"}, MihomoType: "", SingBoxType: "naive",
		MihomoSupport: SupportGap, SingBoxSupport: SupportDocumented,
		DefaultPort: 443, DefaultSecurity: "tls", RequiresPassword: true,
	},
	"shadowtls": {
		ID: "shadowtls", Family: "shadowtls", DisplayName: "ShadowTLS",
		URISchemes: []string{"shadowtls"}, MihomoType: "", SingBoxType: "shadowtls",
		MihomoSupport: SupportToVerify, SingBoxSupport: SupportDocumented,
		DefaultPort: 443, DefaultSecurity: "tls", RequiresPassword: true,
	},
	"mieru": {
		ID: "mieru", Family: "mieru", DisplayName: "Mieru",
		URISchemes: []string{"mieru", "mierus"}, MihomoType: "mieru", SingBoxType: "",
		MihomoSupport: SupportDocumented, SingBoxSupport: SupportToVerify,
		DefaultPort: 443, RequiresPassword: true,
	},
	"tor": {
		ID: "tor", Family: "tor", DisplayName: "Tor",
		URISchemes: nil, MihomoType: "", SingBoxType: "tor",
		MihomoSupport: SupportGap, SingBoxSupport: SupportDocumented,
		DefaultPort: 9050,
	},
	"tailscale": {
		ID: "tailscale", Family: "tailscale", DisplayName: "Tailscale",
		URISchemes: nil, MihomoType: "", SingBoxType: "tailscale",
		MihomoSupport: SupportGap, SingBoxSupport: SupportDocumented,
		DefaultPort: 41641,
	},
}

// Lookup returns the descriptor for a protocol. It must be used before
// accepting a node from an untrusted source.
func Lookup(protocol string) (Descriptor, bool) {
	d, ok := protocolDescriptors[protocol]
	return d, ok
}

// MVPDescriptors returns the confirmed MVP protocol family descriptors.
func MVPDescriptors() []Descriptor {
	out := make([]Descriptor, 0, len(protocolDescriptors))
	for _, d := range protocolDescriptors {
		if d.MVP {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
