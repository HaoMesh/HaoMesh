package protocol

import "strings"

// Codec describes one canonical proxy protocol at the import/export
// boundaries. Each protocol file registers its codec from init, so adding a
// protocol means adding one module instead of editing a central parse/render
// switch.
//
// Link handlers are required. Clash handlers are required for protocols that
// Mihomo can carry; ClashTypes lists the Clash "type" values this module
// accepts on import (HTTP and HTTPS share "http"). sing-box and V2Ray handlers
// are added in Phase 1c.
type Codec struct {
	// Protocol is the canonical protocol name stored in domain.Node.Protocol.
	Protocol string
	// Schemes are the share-link schemes that map to this protocol.
	Schemes []string
	// ClashTypes are the Clash/Mihomo proxy types handled by ParseClash.
	ClashTypes []string
	// KnownQuery reports whether a query parameter is already represented by
	// the canonical node and must not be copied into Node.Extra. It may be nil.
	KnownQuery func(key string) bool
	Parse      func(raw, scheme string) (*Node, string, error)
	Render     func(*Node) (string, error)
	// ParseClash fills the canonical fields from one Clash proxy map. The
	// wrapper already populates Server, Port and Extra.
	ParseClash func(*Node, map[string]any) error
	// RenderClash writes protocol fields onto an existing Clash proxy map; the
	// wrapper already sets name, server and port.
	RenderClash func(map[string]any, *Node) error
	// SingBoxType is the sing-box outbound type used when rendering.
	SingBoxType string
	// SingBoxTypes are the sing-box outbound types accepted on import.
	SingBoxTypes []string
	// ParseSingBox fills canonical fields from one sing-box outbound. The
	// wrapper already populates Server, Port and Extra.
	ParseSingBox func(*Node, map[string]any) error
	// RenderSingBox writes protocol fields onto an existing sing-box outbound;
	// the wrapper already sets type, tag, server and server_port.
	RenderSingBox func(map[string]any, *Node) error
	// V2RayTypes are the V2Ray outbound protocol values accepted on import.
	V2RayTypes []string
	// ParseV2Ray fills canonical fields (including Server/Port from settings)
	// from one V2Ray outbound.
	ParseV2Ray func(*Node, map[string]any) error
}

var (
	codecsByProtocol      = make(map[string]*Codec)
	codecsByScheme        = make(map[string]*Codec)
	codecsByClashType     = make(map[string]*Codec)
	codecsBySingBoxType   = make(map[string]*Codec)
	codecsByV2RayProtocol = make(map[string]*Codec)
)

func registerCodec(codec *Codec) {
	if codec == nil || codec.Protocol == "" || codec.Parse == nil || codec.Render == nil {
		panic("protocol: invalid codec")
	}
	if _, exists := codecsByProtocol[codec.Protocol]; exists {
		panic("protocol: duplicate codec for " + codec.Protocol)
	}
	codecsByProtocol[codec.Protocol] = codec
	for _, raw := range codec.Schemes {
		scheme := strings.ToLower(strings.TrimSpace(raw))
		if scheme == "" {
			continue
		}
		if _, exists := codecsByScheme[scheme]; exists {
			panic("protocol: duplicate link scheme " + scheme)
		}
		codecsByScheme[scheme] = codec
	}
	for _, raw := range codec.ClashTypes {
		clashType := strings.ToLower(strings.TrimSpace(raw))
		if clashType == "" {
			continue
		}
		if _, exists := codecsByClashType[clashType]; exists {
			panic("protocol: duplicate clash type " + clashType)
		}
		codecsByClashType[clashType] = codec
	}
	for _, raw := range codec.SingBoxTypes {
		singBoxType := strings.ToLower(strings.TrimSpace(raw))
		if singBoxType == "" {
			continue
		}
		if _, exists := codecsBySingBoxType[singBoxType]; exists {
			panic("protocol: duplicate sing-box type " + singBoxType)
		}
		codecsBySingBoxType[singBoxType] = codec
	}
	for _, raw := range codec.V2RayTypes {
		v2rayType := strings.ToLower(strings.TrimSpace(raw))
		if v2rayType == "" {
			continue
		}
		if _, exists := codecsByV2RayProtocol[v2rayType]; exists {
			panic("protocol: duplicate v2ray outbound protocol " + v2rayType)
		}
		codecsByV2RayProtocol[v2rayType] = codec
	}
}

func lookupCodecByScheme(scheme string) (*Codec, bool) {
	codec, ok := codecsByScheme[strings.ToLower(scheme)]
	return codec, ok
}

func lookupCodecByProtocol(protocol string) (*Codec, bool) {
	codec, ok := codecsByProtocol[protocol]
	return codec, ok
}

func lookupCodecByClashType(clashType string) (*Codec, bool) {
	codec, ok := codecsByClashType[strings.ToLower(clashType)]
	return codec, ok
}

func lookupCodecBySingBoxType(singBoxType string) (*Codec, bool) {
	codec, ok := codecsBySingBoxType[strings.ToLower(singBoxType)]
	return codec, ok
}

func lookupCodecByV2RayProtocol(v2rayType string) (*Codec, bool) {
	codec, ok := codecsByV2RayProtocol[strings.ToLower(v2rayType)]
	return codec, ok
}

// commonQueryKeys are represented in Security or Transport for every protocol.
var commonQueryKeys = map[string]bool{
	"sni": true, "fp": true, "alpn": true, "insecure": true,
	"path": true, "host": true, "serviceName": true,
}

func isKnownQuery(protocol, key string) bool {
	if commonQueryKeys[key] {
		return true
	}
	codec, ok := codecsByProtocol[protocol]
	return ok && codec.KnownQuery != nil && codec.KnownQuery(key)
}
