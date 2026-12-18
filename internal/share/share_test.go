package share

import (
	"encoding/base64"
	"strings"
	"testing"

	"haomesh/internal/domain"
	"haomesh/internal/protocol"
	"haomesh/internal/store"
)

func testVLESS(server, name string) RenderNode {
	return RenderNode{
		ID:          name + "-0000-0000-0000-000000000000",
		DisplayName: name,
		Node: &domain.Node{
			Protocol:  "vless",
			Server:    server,
			Port:      443,
			UUID:      "11111111-1111-1111-1111-111111111111",
			Transport: domain.Transport{Type: "tcp"},
			Security:  domain.Security{Type: "tls", SNI: "example.com"},
			Extra:     map[string]string{"encryption": "none"},
		},
	}
}

func TestTokenGeneration(t *testing.T) {
	token, hash, prefix, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if !ValidToken(token) {
		t.Fatalf("generated token is not valid: %q", token)
	}
	if len(hash) != 64 || strings.ToLower(hash) != hash {
		t.Fatalf("hash = %q, want 64 lowercase hex", hash)
	}
	if hash != HashToken(token) {
		t.Fatal("hash does not match HashToken")
	}
	if len(prefix) != 8 || !strings.HasPrefix(token, prefix) {
		t.Fatalf("prefix = %q", prefix)
	}
	other, _, _, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if other == token {
		t.Fatal("two generated tokens are identical")
	}
}

func TestValidTokenRejectsMalformed(t *testing.T) {
	cases := []string{
		"",
		"short",
		strings.Repeat("a", 42),
		base64.RawURLEncoding.EncodeToString([]byte("not-32-bytes")),
	}
	for _, in := range cases {
		if ValidToken(in) {
			t.Fatalf("ValidToken(%q) = true", in)
		}
	}
}

func TestRenderClashValidAndOrdered(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		testVLESS("beta.example.com", "Beta"),
		testVLESS("alpha.example.com", "Alpha"),
	}
	doc, err := svc.RenderNodes(store.ShareFormatClash, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("node count = %d", doc.NodeCount)
	}
	if doc.ContentType != clashContentType {
		t.Fatalf("content type = %q", doc.ContentType)
	}
	body := string(doc.Content)
	for _, want := range []string{"proxy-groups:", "MATCH,PROXY", "name: PROXY"} {
		if !strings.Contains(body, want) {
			t.Fatalf("clash yaml missing %q:\n%s", want, body)
		}
	}
	parsed, names, err := protocol.ParseClashConfig(doc.Content)
	if err != nil {
		t.Fatalf("parse rendered clash: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("parsed %d proxies", len(parsed))
	}
	if names[0] != "Alpha" || names[1] != "Beta" {
		t.Fatalf("names = %v, want stable display-name order", names)
	}
	if !strings.Contains(doc.ETag, `"`) {
		t.Fatalf("ETag is not quoted: %q", doc.ETag)
	}
}

func TestRenderSingBoxValid(t *testing.T) {
	svc := &Service{}
	doc, err := svc.RenderNodes(store.ShareFormatSingBox, []RenderNode{
		testVLESS("beta.example.com", "Beta"),
		testVLESS("alpha.example.com", "Alpha"),
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if doc.ContentType != singboxContentType {
		t.Fatalf("content type = %q", doc.ContentType)
	}
	body := string(doc.Content)
	for _, want := range []string{`"tag": "PROXY"`, `"final": "PROXY"`, `"type": "selector"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("sing-box json missing %q:\n%s", want, body)
		}
	}
	parsed, tags, err := protocol.ParseSingBoxConfig(doc.Content)
	if err != nil {
		t.Fatalf("parse rendered sing-box: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("parsed %d outbounds", len(parsed))
	}
	if tags[0] != "Alpha" || tags[1] != "Beta" {
		t.Fatalf("tags = %v, want stable display-name order", tags)
	}
}

func TestRenderLinksAndBase64(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		testVLESS("beta.example.com", "Beta"),
		testVLESS("alpha.example.com", "Alpha"),
	}
	links, err := svc.RenderNodes(store.ShareFormatLinks, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(links.Content)), "\n")
	if len(lines) != 2 {
		t.Fatalf("link lines = %d", len(lines))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "vless://") {
			t.Fatalf("unexpected link %q", line)
		}
		if _, _, err := protocol.Parse(line); err != nil {
			t.Fatalf("rendered link is not parseable: %v", err)
		}
	}

	encoded, err := svc.RenderNodes(store.ShareFormatBase64, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(string(encoded.Content))
	if err != nil {
		t.Fatalf("base64 body does not decode: %v", err)
	}
	decodedLines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(decodedLines) != 2 {
		t.Fatalf("decoded base64 lines = %d", len(decodedLines))
	}
}

func TestRenderV2rayGoldenAndRoundtrip(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		testVLESS("beta.example.com", "Beta"),
		testVLESS("alpha.example.com", "Alpha"),
	}
	linksDoc, err := svc.RenderNodes(store.ShareFormatLinks, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := svc.RenderNodes(store.ShareFormatV2ray, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("node count = %d", doc.NodeCount)
	}
	if doc.ContentType != textContentType {
		t.Fatalf("content type = %q", doc.ContentType)
	}
	// Golden: v2ray body is the standard-base64 form of the plain links export.
	want := base64.StdEncoding.EncodeToString(linksDoc.Content)
	if string(doc.Content) != want {
		t.Fatalf("v2ray body mismatch:\n got %q\nwant %q", doc.Content, want)
	}
	raw, err := base64.StdEncoding.DecodeString(string(doc.Content))
	if err != nil {
		t.Fatalf("v2ray body does not decode: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("decoded v2ray lines = %d, want 2", len(lines))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "vless://") {
			t.Fatalf("unexpected v2ray link %q", line)
		}
		if _, _, err := protocol.Parse(line); err != nil {
			t.Fatalf("v2ray link is not parseable: %v", err)
		}
	}
}

func TestRenderV2rayEmpty(t *testing.T) {
	svc := &Service{}
	doc, err := svc.RenderNodes(store.ShareFormatV2ray, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 0 || len(doc.Content) != 0 {
		t.Fatalf("empty v2ray doc: nodes=%d body=%q", doc.NodeCount, doc.Content)
	}
}

func TestValidShareFormats(t *testing.T) {
	for _, format := range []string{
		store.ShareFormatClash, store.ShareFormatSingBox,
		store.ShareFormatBase64, store.ShareFormatLinks, store.ShareFormatV2ray,
		store.ShareFormatStash, store.ShareFormatSurfboard,
		store.ShareFormatLoon,
		store.ShareFormatQuantumultX,
		store.ShareFormatEgern,
	} {
		if !store.ValidShareFormat(format) {
			t.Fatalf("ValidShareFormat(%q) = false", format)
		}
		if _, err := (&Service{}).RenderNodes(format, nil, 10); err != nil {
			t.Fatalf("RenderNodes(%q) rejected: %v", format, err)
		}
	}
	for _, format := range []string{"", "V2RAY", "v2ray ", "yaml", "sing-box"} {
		if store.ValidShareFormat(format) {
			t.Fatalf("ValidShareFormat(%q) = true", format)
		}
		if _, err := (&Service{}).RenderNodes(format, nil, 10); err == nil {
			t.Fatalf("RenderNodes(%q) did not reject unsupported format", format)
		}
	}
}

func TestRenderETagIsDeterministic(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{testVLESS("alpha.example.com", "Alpha")}
	first, err := svc.RenderNodes(store.ShareFormatClash, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.RenderNodes(store.ShareFormatClash, nodes, 10)
	if err != nil {
		t.Fatal(err)
	}
	if first.ETag != second.ETag {
		t.Fatalf("ETag changed for identical input: %q != %q", first.ETag, second.ETag)
	}
	changed, err := svc.RenderNodes(store.ShareFormatClash,
		[]RenderNode{testVLESS("other.example.com", "Alpha")}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if changed.ETag == first.ETag {
		t.Fatal("ETag did not change when content changed")
	}
}

func TestRenderAppliesMaxNodes(t *testing.T) {
	svc := &Service{}
	nodes := []RenderNode{
		testVLESS("c.example.com", "C"),
		testVLESS("a.example.com", "A"),
		testVLESS("b.example.com", "B"),
	}
	doc, err := svc.RenderNodes(store.ShareFormatLinks, nodes, 2)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("node count = %d, want 2", doc.NodeCount)
	}
	lines := strings.Split(strings.TrimSpace(string(doc.Content)), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	// Sorted by display name, so A and B survive the cap.
	if !strings.Contains(lines[0], "a.example.com") || !strings.Contains(lines[1], "b.example.com") {
		t.Fatalf("unexpected nodes after cap: %v", lines)
	}
}

func TestNamesAreUniqueAndReservedSafe(t *testing.T) {
	nodes := []RenderNode{
		{ID: "id-11111111", DisplayName: "Dup", Node: testVLESS("a.example.com", "x").Node},
		{ID: "id-22222222", DisplayName: "Dup", Node: testVLESS("b.example.com", "y").Node},
		{ID: "id-33333333", DisplayName: "PROXY", Node: testVLESS("c.example.com", "z").Node},
	}
	named := assignNames(nodes)
	seen := map[string]bool{}
	for _, n := range named {
		if seen[n.Name] {
			t.Fatalf("duplicate proxy name %q", n.Name)
		}
		seen[n.Name] = true
		if strings.EqualFold(n.Name, "proxy") {
			t.Fatalf("reserved name was not escaped: %q", n.Name)
		}
	}
}

func TestRenderEmptyClashStaysParseable(t *testing.T) {
	svc := &Service{}
	doc, err := svc.RenderNodes(store.ShareFormatClash, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 0 {
		t.Fatalf("node count = %d", doc.NodeCount)
	}
	parsed, _, err := protocol.ParseClashConfig(doc.Content)
	if err != nil {
		t.Fatalf("empty clash config is not parseable: %v", err)
	}
	if len(parsed) != 0 {
		t.Fatalf("parsed %d proxies from empty config", len(parsed))
	}
}
