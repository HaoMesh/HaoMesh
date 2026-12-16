package pool

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"haomesh/internal/chain"
	"haomesh/internal/credential"
	credentialstore "haomesh/internal/credential/storeadapter"
	"haomesh/internal/host"
	hoststore "haomesh/internal/host/storeadapter"
	"haomesh/internal/ingest"
	ingeststore "haomesh/internal/ingest/storeadapter"
	"haomesh/internal/secret"
	"haomesh/internal/store"
)

func newTestCredentialResolver(t *testing.T, st *store.Store, key []byte) credential.Resolver {
	t.Helper()
	box, err := secret.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return credentialstore.New(st, box)
}

type testPoolRecordStore struct {
	st *store.Store
}

func (r testPoolRecordStore) List(ctx context.Context, scope store.TenantScope) ([]store.Pool, error) {
	return store.NewPoolRepository(r.st).List(ctx, scope)
}
func (r testPoolRecordStore) Create(ctx context.Context, scope store.TenantScope, in store.CreatePoolInput) (*store.Pool, error) {
	return store.NewPoolRepository(r.st).Create(ctx, scope, in)
}
func (r testPoolRecordStore) Get(ctx context.Context, scope store.TenantScope, id string) (*store.Pool, error) {
	return store.NewPoolRepository(r.st).Get(ctx, scope, id)
}
func (r testPoolRecordStore) UpdateSettings(ctx context.Context, scope store.TenantScope, id string, in store.UpdatePoolSettingsInput) (*store.Pool, error) {
	return store.NewPoolRepository(r.st).UpdateSettings(ctx, scope, id, in)
}
func (r testPoolRecordStore) UpdateLimits(ctx context.Context, scope store.TenantScope, id string, daily, rate int64) (*store.Pool, error) {
	return store.NewPoolRepository(r.st).UpdateLimits(ctx, scope, id, daily, rate)
}
func (r testPoolRecordStore) Delete(ctx context.Context, scope store.TenantScope, id string) error {
	return store.NewPoolRepository(r.st).Delete(ctx, scope, id)
}

type testPoolNodeSource struct {
	st *store.Store
}

func (s testPoolNodeSource) PoolNodes(ctx context.Context, scope store.TenantScope, expression string, maxNodes int, minTrust string) ([]store.ProbeNode, error) {
	return store.NewPoolRepository(s.st).PoolNodes(ctx, scope, expression, maxNodes, minTrust)
}

type testChainRecordStore struct {
	st *store.Store
}

func (r testChainRecordStore) List(ctx context.Context, scope store.TenantScope) ([]store.Chain, error) {
	return store.NewChainRepository(r.st).List(ctx, scope)
}
func (r testChainRecordStore) Create(ctx context.Context, scope store.TenantScope, in store.CreateChainInput) (*store.Chain, error) {
	return store.NewChainRepository(r.st).Create(ctx, scope, in)
}
func (r testChainRecordStore) Get(ctx context.Context, scope store.TenantScope, id string) (*store.Chain, error) {
	return store.NewChainRepository(r.st).Get(ctx, scope, id)
}
func (r testChainRecordStore) Update(ctx context.Context, scope store.TenantScope, id string, in store.UpdateChainInput) (*store.Chain, error) {
	return store.NewChainRepository(r.st).Update(ctx, scope, id, in)
}
func (r testChainRecordStore) Delete(ctx context.Context, scope store.TenantScope, id string) error {
	return store.NewChainRepository(r.st).Delete(ctx, scope, id)
}
func (r testChainRecordStore) LatestProbe(ctx context.Context, scope store.TenantScope, chainID string) (*store.ChainProbeRequest, error) {
	return store.NewChainProbeRepository(r.st).LatestForChain(ctx, scope, chainID)
}
func (r testChainRecordStore) CreateProbe(ctx context.Context, scope store.TenantScope, chainID, testURL string) (*store.ChainProbeRequest, error) {
	return store.NewChainProbeRepository(r.st).Create(ctx, scope, chainID, testURL)
}

type testChainNodeResolver struct {
	st *store.Store
}

func (r testChainNodeResolver) ResolveNode(ctx context.Context, scope store.TenantScope, expression string) (*store.ProbeNode, error) {
	return store.NewChainRepository(r.st).ResolveNode(ctx, scope, expression)
}

func (r testChainNodeResolver) ListProbeResults(ctx context.Context, scope store.TenantScope, nodeID string, limit int) ([]store.ProbeResult, error) {
	return store.NewProbeRepository(r.st).ListProbeResults(ctx, scope, nodeID, limit)
}

func newTestChainService(t *testing.T, st *store.Store, key []byte, logger *slog.Logger) *chain.Service {
	t.Helper()
	return chain.NewService(testChainRecordStore{st}, testChainNodeResolver{st}, newTestCredentialResolver(t, st, key), logger)
}

func TestCredentialsDeterministic(t *testing.T) {
	svc := NewService([]byte("unit-pool-secret"), nil, nil, nil, nil, nil, nil)
	const tenantID = "11111111-aaaa-bbbb-cccc-222222222222"
	const poolID = "11111111-2222-3333-4444-555555555555"

	user1, pass1 := svc.credentials(tenantID, poolID)
	user2, pass2 := svc.credentials(tenantID, poolID)
	if user1 != user2 || pass1 != pass2 {
		t.Fatalf("credentials are not deterministic: (%q,%q) != (%q,%q)", user1, pass1, user2, pass2)
	}
	if user1 != "pool-11111111" {
		t.Fatalf("username = %q, want pool-11111111", user1)
	}
	if len(pass1) < 40 {
		t.Fatalf("password length = %d, want at least 40", len(pass1))
	}
	if strings.ContainsAny(user1+pass1, ":\r\n") {
		t.Fatalf("credentials contain a forbidden character")
	}

	// Tenant and pool both participate in the derivation.
	if _, other := svc.credentials("99999999-aaaa-bbbb-cccc-222222222222", poolID); other == pass1 {
		t.Fatal("password did not change with tenant")
	}
	if _, other := svc.credentials(tenantID, "99999999-2222-3333-4444-555555555555"); other == pass1 {
		t.Fatal("password did not change with pool")
	}

	// A different key yields a different password.
	otherSvc := NewService([]byte("another-secret"), nil, nil, nil, nil, nil, nil)
	if _, other := otherSvc.credentials(tenantID, poolID); other == pass1 {
		t.Fatal("password did not change with the node-secret key")
	}
}

func TestServiceRefusesWithoutKey(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, nil, nil, nil)
	if _, err := svc.Render(context.Background(), &store.Pool{ID: uuid.NewString(), TenantID: uuid.NewString()}); err == nil {
		t.Fatal("Render accepted a service without a node-secret key")
	}
}

func openPoolTestStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestServiceRenderIntegration(t *testing.T) {
	s := openPoolTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Pool Render", Slug: "pool-render-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	publicSource, err := store.NewSourceRepository(s).Create(ctx, scope, store.Source{
		Name: "public", Kind: "manual", Visibility: "public", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	privateSource, err := store.NewSourceRepository(s).Create(ctx, scope, store.Source{
		Name: "private", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	const secretKey = "pool-integration-secret"
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(s), []byte("pool-integration-identity"), []byte(secretKey), logger)
	if _, err := ing.ImportContent(ctx, scope, publicSource.ID, strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@public-a.example.com:443?security=tls&type=tcp&sni=a.example.com#PublicA",
		"vless://22222222-2222-2222-2222-222222222222@public-b.example.com:443?security=tls&type=tcp&sni=b.example.com#PublicB",
	}, "\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := ing.ImportContent(ctx, scope, privateSource.ID, strings.Join([]string{
		"vless://33333333-3333-3333-3333-333333333333@private.example.com:443?security=tls&type=tcp&sni=p.example.com#Private",
		"vless://44444444-4444-4444-4444-444444444444@blocked.example.com:443?security=tls&type=tcp#Blocked",
	}, "\n")); err != nil {
		t.Fatal(err)
	}

	// Block one node so the dynamic exclusion is exercised.
	all, err := store.NewPoolRepository(s).PoolNodes(ctx, scope, "proto:vless", 100, "T1")
	if err != nil {
		t.Fatal(err)
	}
	var blockedID string
	for _, n := range all {
		if n.Server == "blocked.example.com" {
			blockedID = n.ID
		}
	}
	if blockedID == "" {
		t.Fatal("blocked node not found")
	}
	if err := store.NewTagRepository(s).ApplyManualTags(ctx, scope, blockedID,
		[]store.TagKey{{Namespace: "flag", Value: "blocked"}}, nil); err != nil {
		t.Fatal(err)
	}

	p, err := store.NewPoolRepository(s).Create(ctx, scope, store.CreatePoolInput{
		Name: "Pool-Render", Expression: "proto:vless", Strategy: store.PoolStrategyURLTest,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1",
		ListenPort: 18200, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc := NewService([]byte(secretKey), testPoolRecordStore{s}, testPoolNodeSource{s}, newTestChainService(t, s, []byte(secretKey), logger), host.NewService(hoststore.New(s)), newTestCredentialResolver(t, s, []byte(secretKey)), logger)
	preview, err := svc.Render(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if preview.NodeCount != 3 {
		t.Fatalf("node count = %d, want 3 (2 public + 1 private, blocked excluded)", preview.NodeCount)
	}
	if preview.Strategy != store.PoolStrategyURLTest || preview.ListenAddr != "127.0.0.1" || preview.ListenPort != 18200 {
		t.Fatalf("preview metadata = %+v", preview)
	}
	if preview.Username == "" || preview.Password == "" {
		t.Fatal("preview did not return derived credentials")
	}

	var doc map[string]any
	if err := yaml.Unmarshal(preview.Content, &doc); err != nil {
		t.Fatalf("rendered YAML does not parse: %v\n%s", err, preview.Content)
	}
	if doc["mixed-port"] != 18200 {
		t.Fatalf("mixed-port = %v", doc["mixed-port"])
	}
	if doc["bind-address"] != "127.0.0.1" {
		t.Fatalf("bind-address = %v", doc["bind-address"])
	}
	auth, ok := doc["authentication"].([]any)
	if !ok || len(auth) != 1 || auth[0] != preview.Username+":"+preview.Password {
		t.Fatalf("authentication = %v", doc["authentication"])
	}
	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 3 {
		t.Fatalf("proxies = %v", doc["proxies"])
	}
	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) != 1 {
		t.Fatalf("proxy-groups = %v", doc["proxy-groups"])
	}
	group, _ := groups[0].(map[string]any)
	if group["name"] != "Pool-Render" || group["type"] != store.PoolStrategyURLTest {
		t.Fatalf("proxy group = %+v", group)
	}
	if body := string(preview.Content); !strings.Contains(body, "private.example.com") {
		t.Fatal("private node was not rendered into the authenticated pool")
	}
	if body := string(preview.Content); strings.Contains(body, "blocked.example.com") {
		t.Fatal("blocked node leaked into the pool")
	}

	// Rendering is deterministic: same node set, same order, same credentials.
	again, err := svc.Render(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again.Content, preview.Content) || again.Username != preview.Username || again.Password != preview.Password {
		t.Fatal("rendered pool changed between identical renders")
	}

	// An empty selector is a clear error, not an invalid YAML document.
	empty, err := store.NewPoolRepository(s).Create(ctx, scope, store.CreatePoolInput{
		Name: "Pool-Empty", Expression: "proto:no-such-protocol", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenPort: 18201, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Render(ctx, empty); !errors.Is(err, ErrEmptyPool) {
		t.Fatalf("empty pool render = %v, want ErrEmptyPool", err)
	}

	// Credentials must never reach logs.
	logged := logBuf.String()
	if strings.Contains(logged, preview.Username) || strings.Contains(logged, preview.Password) {
		t.Fatalf("logs leaked pool credentials:\n%s", logged)
	}
}

func TestServiceRenderHostsIntegration(t *testing.T) {
	s := openPoolTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Pool Hosts", Slug: "pool-hosts-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(s).Create(ctx, scope, store.Source{
		Name: "hosts", Kind: "manual", Visibility: "public", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const secretKey = "pool-hosts-secret"
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(s), []byte("pool-hosts-identity"), []byte(secretKey), logger)
	if _, err := ing.ImportContent(ctx, scope, source.ID,
		"vless://11111111-1111-1111-1111-111111111111@host-node.example.com:443?security=tls&type=tcp#HostNode"); err != nil {
		t.Fatal(err)
	}

	pools := store.NewPoolRepository(s)
	poolA, err := pools.Create(ctx, scope, store.CreatePoolInput{
		Name: "Hosts-A", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19200, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	poolB, err := pools.Create(ctx, scope, store.CreatePoolInput{
		Name: "Hosts-B", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19201, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	share, err := store.NewShareRepository(s).Create(ctx, scope, store.CreateShareInput{
		Name: "Hosts Share", Expression: "proto:vless", Format: store.ShareFormatClash,
		TokenHash: strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
		MaxNodes:  10,
	})
	if err != nil {
		t.Fatal(err)
	}

	hosts := store.NewHostRepository(s)
	mustCreate := func(in store.CreateHostInput) {
		t.Helper()
		if _, err := hosts.Create(ctx, scope, in); err != nil {
			t.Fatalf("create host %s: %v", in.Hostname, err)
		}
	}
	mustCreate(store.CreateHostInput{Hostname: "global.example.com", IP: "192.0.2.1", Scope: store.HostScopeGlobal, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "pool.example.com", IP: "192.0.2.2", Scope: store.HostScopePool, ScopeID: poolA.ID, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.3", Scope: store.HostScopeGlobal, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.4", Scope: store.HostScopePool, ScopeID: poolA.ID, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "off.example.com", IP: "192.0.2.5", Scope: store.HostScopePool, ScopeID: poolA.ID, Enabled: false})
	mustCreate(store.CreateHostInput{Hostname: "share.example.com", IP: "192.0.2.6", Scope: store.HostScopeShare, ScopeID: share.ID, Enabled: true})

	svc := NewService([]byte(secretKey), testPoolRecordStore{s}, testPoolNodeSource{s}, newTestChainService(t, s, []byte(secretKey), logger), host.NewService(hoststore.New(s)), newTestCredentialResolver(t, s, []byte(secretKey)), logger)
	renderHosts := func(p *store.Pool) map[string]string {
		t.Helper()
		preview, err := svc.Render(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Hosts map[string]string `yaml:"hosts"`
		}
		if err := yaml.Unmarshal(preview.Content, &doc); err != nil {
			t.Fatalf("rendered YAML does not parse: %v\n%s", err, preview.Content)
		}
		return doc.Hosts
	}

	gotA := renderHosts(poolA)
	wantA := map[string]string{
		"global.example.com": "192.0.2.1",
		"pool.example.com":   "192.0.2.2",
		"dup.example.com":    "192.0.2.4",
	}
	if !equalHostMaps(gotA, wantA) {
		t.Fatalf("pool A hosts = %v, want %v", gotA, wantA)
	}
	for _, forbidden := range []string{"off.example.com", "share.example.com"} {
		if _, ok := gotA[forbidden]; ok {
			t.Fatalf("pool A leaked %s: %v", forbidden, gotA)
		}
	}

	gotB := renderHosts(poolB)
	wantB := map[string]string{
		"global.example.com": "192.0.2.1",
		"dup.example.com":    "192.0.2.3",
	}
	if !equalHostMaps(gotB, wantB) {
		t.Fatalf("pool B hosts = %v, want %v", gotB, wantB)
	}
	for _, forbidden := range []string{"pool.example.com", "share.example.com", "off.example.com"} {
		if _, ok := gotB[forbidden]; ok {
			t.Fatalf("pool B leaked %s: %v", forbidden, gotB)
		}
	}
}

func equalHostMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
