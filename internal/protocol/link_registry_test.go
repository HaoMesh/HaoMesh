package protocol

import (
	"testing"

	"haomesh/internal/domain"
)

// Every MVP protocol must have exactly one link codec, and every advertised
// URI scheme must resolve to that codec. This catches a protocol added to the
// domain registry without a matching share-link module.
func TestLinkRegistryCoversMVPProtocols(t *testing.T) {
	for _, descriptor := range domain.MVPDescriptors() {
		codec, ok := lookupCodecByProtocol(descriptor.ID)
		if !ok {
			t.Errorf("protocol %q has no link codec", descriptor.ID)
			continue
		}
		if codec.Protocol != descriptor.ID {
			t.Errorf("protocol %q registered codec for %q", descriptor.ID, codec.Protocol)
		}
		for _, scheme := range descriptor.URISchemes {
			byScheme, ok := lookupCodecByScheme(scheme)
			if !ok {
				t.Errorf("protocol %q scheme %q is not registered", descriptor.ID, scheme)
				continue
			}
			if byScheme.Protocol != descriptor.ID {
				t.Errorf("scheme %q maps to %q, want %q", scheme, byScheme.Protocol, descriptor.ID)
			}
		}
	}
}

// Every MVP protocol that Mihomo can carry must own its Clash import/export
// handlers, and every advertised Clash type must resolve to that codec.
func TestCodecRegistryCoversClashHandlers(t *testing.T) {
	for _, descriptor := range domain.MVPDescriptors() {
		codec, ok := lookupCodecByProtocol(descriptor.ID)
		if !ok {
			t.Errorf("protocol %q has no codec", descriptor.ID)
			continue
		}
		if descriptor.MihomoType == "" {
			continue
		}
		if codec.ParseClash == nil || codec.RenderClash == nil {
			t.Errorf("protocol %q is Mihomo-capable but has no Clash handlers", descriptor.ID)
		}
		for _, clashType := range codec.ClashTypes {
			byType, ok := lookupCodecByClashType(clashType)
			if !ok {
				t.Errorf("protocol %q Clash type %q is not registered", descriptor.ID, clashType)
				continue
			}
			if byType.Protocol != descriptor.ID {
				t.Errorf("Clash type %q maps to %q, want %q", clashType, byType.Protocol, descriptor.ID)
			}
		}
	}
}

// Every MVP protocol must also own its sing-box import/export handlers, and
// every advertised sing-box type must resolve back to the protocol.
func TestCodecRegistryCoversSingBoxHandlers(t *testing.T) {
	for _, descriptor := range domain.MVPDescriptors() {
		codec, ok := lookupCodecByProtocol(descriptor.ID)
		if !ok {
			t.Errorf("protocol %q has no codec", descriptor.ID)
			continue
		}
		if codec.SingBoxType == "" || codec.ParseSingBox == nil || codec.RenderSingBox == nil {
			t.Errorf("protocol %q has no sing-box handlers", descriptor.ID)
		}
		for _, singBoxType := range codec.SingBoxTypes {
			byType, ok := lookupCodecBySingBoxType(singBoxType)
			if !ok {
				t.Errorf("protocol %q sing-box type %q is not registered", descriptor.ID, singBoxType)
				continue
			}
			if byType.Protocol != descriptor.ID {
				t.Errorf("sing-box type %q maps to %q, want %q", singBoxType, byType.Protocol, descriptor.ID)
			}
		}
	}
}

// V2Ray outbound support is narrower than the MVP protocol set; each
// implemented protocol must still resolve through the registry.
func TestCodecRegistryCoversV2RayHandlers(t *testing.T) {
	for _, v2rayType := range []string{"vmess", "vless", "trojan", "shadowsocks", "socks", "http"} {
		codec, ok := lookupCodecByV2RayProtocol(v2rayType)
		if !ok {
			t.Errorf("v2ray outbound protocol %q is not registered", v2rayType)
			continue
		}
		if codec.ParseV2Ray == nil {
			t.Errorf("v2ray outbound protocol %q has no parser", v2rayType)
		}
	}
}

func TestRenderUsesRegisteredCodec(t *testing.T) {
	node := &Node{Protocol: "vless", Server: "example.com", Port: 443, UUID: "uuid"}
	link, err := Render(node)
	if err != nil {
		t.Fatalf("Render(vless): %v", err)
	}
	parsed, _, err := Parse(link)
	if err != nil {
		t.Fatalf("Parse(rendered vless): %v", err)
	}
	if parsed.Protocol != "vless" || parsed.UUID != node.UUID || parsed.Server != node.Server {
		t.Fatalf("round trip = %+v", parsed)
	}
	if _, err := Render(&Node{Protocol: "unknown"}); err == nil {
		t.Fatal("unknown protocol rendered without an error")
	}
}
