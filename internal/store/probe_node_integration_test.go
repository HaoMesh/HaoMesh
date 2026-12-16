package store

import (
	"context"
	"errors"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
)

type probeNodeFixture struct {
	Protocol    string
	Server      string
	Port        int
	Transport   string
	Security    string
	Mux         string
	Extra       string
	DisplayName string
	Visibility  string
	TrustClass  string
	Tier        string
	Enabled     bool
}

func newProbeNodeTenant(t *testing.T, ctx context.Context, s *Store) TenantScope {
	t.Helper()
	id := uuid.NewString()
	tenants := NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, Tenant{ID: id, Name: "P3 probe node test", Slug: "p3-node-" + id[:8]}); err != nil {
		t.Fatalf("ensure tenant: %v", err)
	}
	scope := TenantScope{TenantID: id}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })
	return scope
}

func insertProbeNodeFixture(t *testing.T, ctx context.Context, s *Store, tenantID, nodeID string, f probeNodeFixture) {
	t.Helper()
	if f.Server == "" {
		f.Server = "203.0.113.10"
	}
	if f.Port == 0 {
		f.Port = 443
	}
	if f.Transport == "" {
		f.Transport = "{}"
	}
	if f.Security == "" {
		f.Security = "{}"
	}
	if f.Mux == "" {
		f.Mux = "{}"
	}
	if f.Extra == "" {
		f.Extra = "{}"
	}
	if f.Visibility == "" {
		f.Visibility = "private"
	}
	if f.TrustClass == "" {
		f.TrustClass = "T4"
	}
	if f.Tier == "" {
		f.Tier = "probation"
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO nodes
		   (id, tenant_id, identity_hash, protocol, server, port,
		    transport, security, mux, extra, display_name, visibility, trust_class, tier, enabled)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,$12,$13,$14,$15)`,
		nodeID, tenantID, "hash-"+nodeID, f.Protocol, f.Server, f.Port,
		f.Transport, f.Security, f.Mux, f.Extra, f.DisplayName, f.Visibility, f.TrustClass, f.Tier, f.Enabled)
	if err != nil {
		t.Fatalf("insert node %s: %v", nodeID, err)
	}
}

func TestProbeNodesIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeNodeTenant(t, ctx, s)
	repo := NewProbeRepository(s)

	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	insertProbeNodeFixture(t, ctx, s, scope.TenantID, ids[2], probeNodeFixture{
		Protocol:    "vless",
		Transport:   `{"type":"ws","path":"/ws","host":"cdn.example.com"}`,
		Security:    `{"type":"tls","sni":"example.com","fingerprint":"chrome","alpn":["h2","http/1.1"],"insecure":true}`,
		Mux:         `{"enabled":true,"protocol":"h2mux","maxStreams":8}`,
		Extra:       `{"encryption":"none","headerType":"none"}`,
		DisplayName: "Full Node",
		Visibility:  "public",
		TrustClass:  "T2",
		Tier:        "good",
		Enabled:     true,
	})
	insertProbeNodeFixture(t, ctx, s, scope.TenantID, ids[0], probeNodeFixture{
		Protocol: "vmess",
		Enabled:  true,
	})
	insertProbeNodeFixture(t, ctx, s, scope.TenantID, ids[1], probeNodeFixture{
		Protocol: "socks5",
		Enabled:  false,
	})

	// Requested out of order and with a duplicate: result is id-ordered and
	// deduplicated.
	got, err := repo.ProbeNodes(ctx, scope, []string{ids[2], ids[0], ids[1], ids[0]})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("ProbeNodes returned %d nodes, want 3", len(got))
	}
	wantOrder := append([]string(nil), ids...)
	sort.Strings(wantOrder)
	for i, id := range wantOrder {
		if got[i].ID != id {
			t.Fatalf("result[%d] id = %s, want %s (order %v)", i, got[i].ID, id, wantOrder)
		}
	}

	byID := map[string]ProbeNode{}
	for _, n := range got {
		byID[n.ID] = n
	}
	full := byID[ids[2]]
	if full.Protocol != "vless" || full.Server != "203.0.113.10" || full.Port != 443 {
		t.Fatalf("full node endpoint = %+v", full)
	}
	if full.DisplayName != "Full Node" || full.Visibility != "public" || full.TrustClass != "T2" || full.Tier != "good" {
		t.Fatalf("full node metadata = %+v", full)
	}
	if full.TransportJSON == "" || full.SecurityJSON == "" || full.MuxJSON == "" || full.ExtraJSON == "" {
		t.Fatalf("canonical JSON columns missing: %+v", full)
	}

	dn, err := full.DomainNode()
	if err != nil {
		t.Fatal(err)
	}
	if dn.Protocol != "vless" || dn.Server != "203.0.113.10" || dn.Port != 443 {
		t.Fatalf("domain endpoint = %+v", dn)
	}
	if dn.Transport.Type != "ws" || dn.Transport.Path != "/ws" || dn.Transport.Host != "cdn.example.com" {
		t.Fatalf("domain transport = %+v", dn.Transport)
	}
	if dn.Security.Type != "tls" || dn.Security.SNI != "example.com" ||
		dn.Security.Fingerprint != "chrome" || !dn.Security.Insecure {
		t.Fatalf("domain security = %+v", dn.Security)
	}
	if len(dn.Security.ALPN) != 2 || dn.Security.ALPN[0] != "h2" || dn.Security.ALPN[1] != "http/1.1" {
		t.Fatalf("domain alpn = %v", dn.Security.ALPN)
	}
	if !dn.Mux.Enabled || dn.Mux.Protocol != "h2mux" || dn.Mux.MaxStreams != 8 {
		t.Fatalf("domain mux = %+v", dn.Mux)
	}
	if dn.Extra["encryption"] != "none" || dn.Extra["headerType"] != "none" {
		t.Fatalf("domain extra = %v", dn.Extra)
	}

	minimal, err := byID[ids[0]].DomainNode()
	if err != nil {
		t.Fatal(err)
	}
	if minimal.Protocol != "vmess" || minimal.Transport.Type != "tcp" || minimal.Security.Type != "none" {
		t.Fatalf("minimal domain node = %+v", minimal)
	}
	if minimal.Extra == nil {
		t.Fatal("minimal domain extra map is nil, want empty map")
	}

	// Tenant isolation: another tenant's node ids are never returned, in either
	// direction.
	other := newProbeNodeTenant(t, ctx, s)
	otherNode := uuid.NewString()
	insertProbeNodeFixture(t, ctx, s, other.TenantID, otherNode, probeNodeFixture{Protocol: "trojan", Enabled: true})

	if leaked, err := repo.ProbeNodes(ctx, scope, []string{otherNode}); err != nil {
		t.Fatal(err)
	} else if len(leaked) != 0 {
		t.Fatalf("cross-tenant read returned %d nodes", len(leaked))
	}
	if leaked, err := repo.ProbeNodes(ctx, other, []string{ids[0], otherNode}); err != nil {
		t.Fatal(err)
	} else if len(leaked) != 1 || leaked[0].ID != otherNode {
		t.Fatalf("other tenant read = %+v, want only its own node", leaked)
	}

	if _, err := repo.ProbeNodes(ctx, scope, nil); err == nil {
		t.Fatal("empty id list was accepted")
	}
	tooMany := make([]string, maxProbeNodeIDs+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	if _, err := repo.ProbeNodes(ctx, scope, tooMany); err == nil {
		t.Fatal("oversized id list was accepted")
	}
	if _, err := repo.ProbeNodes(ctx, scope, []string{"not-a-uuid"}); err == nil {
		t.Fatal("invalid node id was accepted")
	}
	if _, err := repo.ProbeNodes(ctx, TenantScope{}, []string{ids[0]}); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}
	if missing, err := repo.ProbeNodes(ctx, scope, []string{uuid.NewString()}); err != nil || len(missing) != 0 {
		t.Fatalf("missing node lookup = %d, %v, want 0", len(missing), err)
	}
}

func TestProbeNodeDomainNode(t *testing.T) {
	p := ProbeNode{
		ID:            uuid.NewString(),
		Protocol:      "VLESS",
		Server:        "Example.COM.",
		Port:          443,
		TransportJSON: `{"type":"WS","path":" /ws ","host":"CDN.Example.com"}`,
		SecurityJSON:  `{"type":"TLS","sni":"Example.com","fingerprint":"Chrome"}`,
		MuxJSON:       `{"enabled":true}`,
		ExtraJSON:     `{"encryption":"none"}`,
	}
	dn, err := p.DomainNode()
	if err != nil {
		t.Fatal(err)
	}
	if dn.Protocol != "vless" || dn.Server != "example.com" {
		t.Fatalf("normalized endpoint = %+v", dn)
	}
	if dn.Transport.Type != "ws" || dn.Transport.Path != "/ws" || dn.Transport.Host != "cdn.example.com" {
		t.Fatalf("normalized transport = %+v", dn.Transport)
	}
	if dn.Security.Type != "tls" || dn.Security.SNI != "example.com" || dn.Security.Fingerprint != "chrome" {
		t.Fatalf("normalized security = %+v", dn.Security)
	}

	bad := ProbeNode{ID: p.ID, TransportJSON: "{not-json"}
	if _, err := bad.DomainNode(); err == nil {
		t.Fatal("invalid transport json was accepted")
	}
}

func TestUpdateNodeScoreIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	scope := newProbeNodeTenant(t, ctx, s)
	repo := NewProbeRepository(s)
	nodeID := uuid.NewString()
	insertProbeNodeFixture(t, ctx, s, scope.TenantID, nodeID, probeNodeFixture{
		Protocol: "http",
		Tier:     "good",
		Enabled:  true,
	})

	readNode := func(id string) (float64, string, time.Time) {
		t.Helper()
		var score float64
		var tier string
		var updatedAt time.Time
		if err := s.pool.QueryRow(ctx,
			`SELECT score::float8, tier, updated_at FROM nodes WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, id).Scan(&score, &tier, &updatedAt); err != nil {
			t.Fatalf("read node %s: %v", id, err)
		}
		return score, tier, updatedAt
	}

	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	if err := repo.UpdateNodeScore(ctx, scope, nodeID, 150, at); err != nil {
		t.Fatal(err)
	}
	score, tier, updatedAt := readNode(nodeID)
	if score != 100 {
		t.Fatalf("clamped high score = %v, want 100", score)
	}
	if tier != "good" {
		t.Fatalf("tier changed to %q, want good", tier)
	}
	if d := updatedAt.Sub(at); d < -time.Second || d > time.Second {
		t.Fatalf("updated_at = %s, want %s", updatedAt, at)
	}

	if err := repo.UpdateNodeScore(ctx, scope, nodeID, -25, at); err != nil {
		t.Fatal(err)
	}
	if score, _, _ = readNode(nodeID); score != 0 {
		t.Fatalf("clamped low score = %v, want 0", score)
	}

	if err := repo.UpdateNodeScore(ctx, scope, nodeID, 87.654, at); err != nil {
		t.Fatal(err)
	}
	if score, _, _ = readNode(nodeID); math.Abs(score-87.65) > 1e-9 {
		t.Fatalf("rounded score = %v, want 87.65 (numeric(5,2))", score)
	}

	if err := repo.UpdateNodeScore(ctx, scope, nodeID, math.NaN(), at); err != nil {
		t.Fatal(err)
	}
	if score, _, _ = readNode(nodeID); score != 0 {
		t.Fatalf("NaN score = %v, want 0", score)
	}

	if err := repo.UpdateNodeScore(ctx, scope, uuid.NewString(), 50, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing node score update = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateNodeScore(ctx, scope, "not-a-uuid", 50, at); err == nil {
		t.Fatal("invalid node id was accepted")
	}
	if err := repo.UpdateNodeScore(ctx, TenantScope{}, nodeID, 50, at); err == nil {
		t.Fatal("invalid tenant scope was accepted")
	}

	// A different tenant scope must neither update this node nor change its
	// score.
	other := newProbeNodeTenant(t, ctx, s)
	if err := repo.UpdateNodeScore(ctx, other, nodeID, 42, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant score update = %v, want ErrNotFound", err)
	}
	if score, _, _ = readNode(nodeID); score != 0 {
		t.Fatalf("cross-tenant update changed score to %v", score)
	}
}
