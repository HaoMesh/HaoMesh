package protocol

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

// Mieru is supported by the embedded mihomo kernel ("type: mieru"). Links use
// the official mieru:// (protobuf/base64) and mierus:// (human-readable) URL
// formats understood by the mieru client, without pulling in the appctl CLI.
func init() {
	registerCodec(&Codec{
		Protocol:    "mieru",
		Schemes:     []string{"mieru", "mierus"},
		ClashTypes:  []string{"mieru"},
		Parse:       parseMieru,
		Render:      renderMieru,
		ParseClash:  parseClashMieru,
		RenderClash: renderClashMieru,
	})
}

func parseMieru(raw, _ string) (*Node, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("mieru: invalid link: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "mieru":
		payload, err := base64.StdEncoding.DecodeString(raw[strings.Index(raw, "://")+3:])
		if err != nil {
			return nil, "", fmt.Errorf("mieru: decode link: %w", err)
		}
		cfg := &pb.ClientConfig{}
		if err := proto.Unmarshal(payload, cfg); err != nil {
			return nil, "", fmt.Errorf("mieru: decode profile: %w", err)
		}
		if len(cfg.Profiles) == 0 {
			return nil, "", fmt.Errorf("mieru: URL has no profile")
		}
		return nodeFromMieruProfile(cfg.Profiles[0])
	case "mierus":
		profile, err := clientProfileFromSimpleURL(u)
		if err != nil {
			return nil, "", err
		}
		return nodeFromMieruProfile(profile)
	default:
		return nil, "", fmt.Errorf("mieru: unsupported URL scheme %q", u.Scheme)
	}
}

func clientProfileFromSimpleURL(u *url.URL) (*pb.ClientProfile, error) {
	if u.User == nil || u.User.Username() == "" {
		return nil, fmt.Errorf("mieru: URL has no user name")
	}
	password, hasPassword := u.User.Password()
	if !hasPassword || password == "" {
		return nil, fmt.Errorf("mieru: URL has no password")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("mieru: URL has no host")
	}
	profileName := u.Query().Get("profile")
	if profileName == "" {
		profileName = "default"
	}
	q := u.Query()
	ports := q["port"]
	protocols := q["protocol"]
	if len(ports) == 0 || len(ports) != len(protocols) {
		return nil, fmt.Errorf("mieru: URL has invalid port/protocol list")
	}
	port, portRange := parseMieruPort(ports[0])
	if port == 0 && portRange == "" {
		return nil, fmt.Errorf("mieru: URL has invalid port %q", ports[0])
	}
	protocolValue, ok := pb.TransportProtocol_value[strings.ToUpper(protocols[0])]
	if !ok {
		return nil, fmt.Errorf("mieru: URL has invalid transport %q", protocols[0])
	}
	server := &pb.ServerEndpoint{}
	if net.ParseIP(host) != nil {
		server.IpAddress = proto.String(host)
	} else {
		server.DomainName = proto.String(host)
	}
	binding := &pb.PortBinding{}
	if portRange != "" {
		binding.PortRange = proto.String(portRange)
	} else {
		binding.Port = proto.Int32(int32(port))
	}
	protocol := pb.TransportProtocol(protocolValue)
	binding.Protocol = &protocol
	server.PortBindings = []*pb.PortBinding{binding}
	profile := &pb.ClientProfile{
		ProfileName: proto.String(profileName),
		User:        &pb.User{Name: proto.String(u.User.Username()), Password: proto.String(password)},
		Servers:     []*pb.ServerEndpoint{server},
	}
	if value := q.Get("multiplexing"); value != "" {
		level, ok := pb.MultiplexingLevel_value[value]
		if !ok {
			return nil, fmt.Errorf("mieru: invalid multiplexing %q", value)
		}
		multiplex := pb.MultiplexingLevel(level)
		profile.Multiplexing = &pb.MultiplexingConfig{Level: &multiplex}
	}
	if value := q.Get("handshake-mode"); value != "" {
		mode, ok := pb.HandshakeMode_value[value]
		if !ok {
			return nil, fmt.Errorf("mieru: invalid handshake mode %q", value)
		}
		handshake := pb.HandshakeMode(mode)
		profile.HandshakeMode = &handshake
	}
	return profile, nil
}

func parseMieruPort(value string) (port int, portRange string) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "-") {
		parts := strings.SplitN(value, "-", 2)
		start, errStart := strconv.Atoi(parts[0])
		end, errEnd := strconv.Atoi(parts[1])
		if errStart == nil && errEnd == nil && start >= 1 && end <= 65535 && start <= end {
			return start, value
		}
		return 0, ""
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 65535 {
		return 0, ""
	}
	return n, ""
}

func nodeFromMieruProfile(profile *pb.ClientProfile) (*Node, string, error) {
	if profile == nil || profile.GetUser() == nil || profile.GetUser().GetName() == "" || profile.GetUser().GetPassword() == "" {
		return nil, "", fmt.Errorf("mieru: profile has no username or password")
	}
	servers := profile.GetServers()
	if len(servers) == 0 {
		return nil, "", fmt.Errorf("mieru: profile has no server")
	}
	server := servers[0]
	host := server.GetIpAddress()
	if host == "" {
		host = server.GetDomainName()
	}
	if host == "" {
		return nil, "", fmt.Errorf("mieru: profile server has no address")
	}
	bindings := server.GetPortBindings()
	if len(bindings) == 0 {
		return nil, "", fmt.Errorf("mieru: server has no port binding")
	}
	binding := bindings[0]
	port := int(binding.GetPort())
	extra := map[string]string{}
	if binding.GetPortRange() != "" {
		extra["mieru-port-range"] = binding.GetPortRange()
		if parsed, _ := parseMieruPort(binding.GetPortRange()); parsed > 0 {
			port = parsed
		}
	}
	transport := binding.GetProtocol().String()
	if transport != "" && transport != "UNKNOWN_TRANSFER_PROTOCOL" {
		extra["mieru-transport"] = transport
	}
	if mux := profile.GetMultiplexing(); mux != nil && mux.GetLevel() != pb.MultiplexingLevel_MULTIPLEXING_DEFAULT {
		extra["mieru-multiplexing"] = mux.GetLevel().String()
	}
	if mode := profile.GetHandshakeMode(); mode != pb.HandshakeMode_HANDSHAKE_DEFAULT {
		extra["mieru-handshake-mode"] = mode.String()
	}
	n := &Node{
		Protocol: "mieru",
		Server:   host,
		Port:     port,
		Username: profile.GetUser().GetName(),
		Password: profile.GetUser().GetPassword(),
		Extra:    extra,
	}
	return n, profile.GetProfileName(), nil
}

func renderMieru(n *Node) (string, error) {
	transport := strings.ToUpper(strings.TrimSpace(n.Extra["mieru-transport"]))
	if transport == "" {
		transport = "TCP"
	}
	protocolValue, ok := pb.TransportProtocol_value[transport]
	if !ok {
		return "", fmt.Errorf("mieru: invalid transport %q", transport)
	}
	server := &pb.ServerEndpoint{}
	if net.ParseIP(n.Server) != nil {
		server.IpAddress = proto.String(n.Server)
	} else {
		server.DomainName = proto.String(n.Server)
	}
	binding := &pb.PortBinding{}
	protocol := pb.TransportProtocol(protocolValue)
	binding.Protocol = &protocol
	if portStart, portRange := parseMieruPort(n.Extra["mieru-port-range"]); portStart > 0 && portRange != "" {
		binding.PortRange = proto.String(portRange)
	} else {
		binding.Port = proto.Int32(int32(n.Port))
	}
	server.PortBindings = []*pb.PortBinding{binding}
	profile := &pb.ClientProfile{
		ProfileName: proto.String("default"),
		User:        &pb.User{Name: proto.String(n.Username), Password: proto.String(n.Password)},
		Servers:     []*pb.ServerEndpoint{server},
	}
	if value := strings.TrimSpace(n.Extra["mieru-multiplexing"]); value != "" {
		level, ok := pb.MultiplexingLevel_value[value]
		if !ok {
			return "", fmt.Errorf("mieru: invalid multiplexing %q", value)
		}
		multiplex := pb.MultiplexingLevel(level)
		profile.Multiplexing = &pb.MultiplexingConfig{Level: &multiplex}
	}
	if value := strings.TrimSpace(n.Extra["mieru-handshake-mode"]); value != "" {
		mode, ok := pb.HandshakeMode_value[value]
		if !ok {
			return "", fmt.Errorf("mieru: invalid handshake mode %q", value)
		}
		handshake := pb.HandshakeMode(mode)
		profile.HandshakeMode = &handshake
	}
	payload, err := proto.Marshal(&pb.ClientConfig{Profiles: []*pb.ClientProfile{profile}})
	if err != nil {
		return "", fmt.Errorf("mieru: encode profile: %w", err)
	}
	return "mieru://" + base64.StdEncoding.EncodeToString(payload), nil
}

func parseClashMieru(n *Node, m map[string]any) error {
	n.Protocol = "mieru"
	n.Username = asString(m["username"])
	n.Password = asString(m["password"])
	for _, pair := range [][2]string{
		{"mieru-port-range", "port-range"},
		{"mieru-multiplexing", "multiplexing"},
		{"mieru-handshake-mode", "handshake-mode"},
	} {
		if value := asString(m[pair[1]]); value != "" {
			if n.Extra == nil {
				n.Extra = map[string]string{}
			}
			n.Extra[pair[0]] = value
		}
	}
	if value := strings.ToUpper(asString(m["transport"])); value != "" {
		if n.Extra == nil {
			n.Extra = map[string]string{}
		}
		n.Extra["mieru-transport"] = value
	}
	addClashExtras(n, m, clashKnown("name", "type", "server", "port", "port-range", "transport", "username", "password", "multiplexing", "handshake-mode", "traffic-pattern", "udp"))
	return nil
}

func renderClashMieru(m map[string]any, n *Node) error {
	m["type"] = "mieru"
	m["username"] = n.Username
	m["password"] = n.Password
	transport := strings.ToUpper(strings.TrimSpace(n.Extra["mieru-transport"]))
	if transport == "" {
		transport = "TCP"
	}
	m["transport"] = transport
	if portStart, portRange := parseMieruPort(n.Extra["mieru-port-range"]); portStart > 0 && portRange != "" {
		m["port-range"] = portRange
		delete(m, "port")
	}
	if value := strings.TrimSpace(n.Extra["mieru-multiplexing"]); value != "" {
		m["multiplexing"] = value
	}
	if value := strings.TrimSpace(n.Extra["mieru-handshake-mode"]); value != "" {
		m["handshake-mode"] = value
	}
	return nil
}
