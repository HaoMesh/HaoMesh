package share

import (
	"context"
	"encoding/base64"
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
	"haomesh/internal/protocol"
	"haomesh/internal/secret"
	"haomesh/internal/store"
)

func openShareTestStore(t *testing.T) *store.Store {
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

type testShareStore struct {
	st *store.Store
}

func (a testShareStore) Create(ctx context.Context, scope store.TenantScope, in store.CreateShareInput) (*store.Share, error) {
	return store.NewShareRepository(a.st).Create(ctx, scope, in)
}

func (a testShareStore) List(ctx context.Context, scope store.TenantScope) ([]store.Share, error) {
	return store.NewShareRepository(a.st).List(ctx, scope)
}

func (a testShareStore) Get(ctx context.Context, scope store.TenantScope, id string) (*store.Share, error) {
	return store.NewShareRepository(a.st).Get(ctx, scope, id)
}

func (a testShareStore) Delete(ctx context.Context, scope store.TenantScope, id string) error {
	return store.NewShareRepository(a.st).Delete(ctx, scope, id)
}

func (a testShareStore) Revoke(ctx context.Context, scope store.TenantScope, id string) error {
	return store.NewShareRepository(a.st).Revoke(ctx, scope, id)
}

func (a testShareStore) Update(ctx context.Context, scope store.TenantScope, id string, in store.UpdateShareInput) (*store.Share, error) {
	return store.NewShareRepository(a.st).Update(ctx, scope, id, in)
}

func (a testShareStore) RotateToken(ctx context.Context, scope store.TenantScope, id, hash, prefix string) (*store.Share, error) {
	return store.NewShareRepository(a.st).RotateToken(ctx, scope, id, hash, prefix)
}

func (a testShareStore) ShareNodes(ctx context.Context, scope store.TenantScope, expression string, maxNodes int, allowPaid bool) ([]store.ProbeNode, error) {
	return store.NewShareRepository(a.st).ShareNodes(ctx, scope, expression, maxNodes, allowPaid)
}

func (a testShareStore) ShareNodesForShare(ctx context.Context, scope store.TenantScope, sh *store.Share) ([]store.ProbeNode, error) {
	return store.NewShareRepository(a.st).ShareNodesForShare(ctx, scope, sh)
}

func (a testShareStore) GetChain(ctx context.Context, scope store.TenantScope, id string) (*store.Chain, error) {
	return store.NewChainRepository(a.st).Get(ctx, scope, id)
}

func (a testShareStore) ResolveToken(ctx context.Context, tokenHash string) (*store.Share, error) {
	return store.NewShareRepository(a.st).ResolveToken(ctx, tokenHash)
}
func (a testShareStore) CountDistinctDevices(ctx context.Context, scope store.TenantScope, shareID string, window time.Duration, candidate ...string) (int, error) {
	return store.NewShareRepository(a.st).CountDistinctDevices(ctx, scope, shareID, window, candidate...)
}
func (a testShareStore) CountDistinctDevicesByShare(ctx context.Context, scope store.TenantScope, shareIDs []string, window time.Duration) (map[string]int, error) {
	return store.NewShareRepository(a.st).CountDistinctDevicesByShare(ctx, scope, shareIDs, window)
}
func (a testShareStore) ListAccesses(ctx context.Context, scope store.TenantScope, shareID string, limit int) ([]store.ShareAccess, error) {
	return store.NewShareRepository(a.st).ListAccesses(ctx, scope, shareID, limit)
}
func (a testShareStore) RecordAccess(ctx context.Context, scope store.TenantScope, shareID string, access store.ShareAccess) error {
	return store.NewShareRepository(a.st).RecordAccess(ctx, scope, shareID, access)
}

type testTemplateStore struct{ st *store.Store }

func (a testTemplateStore) GetByID(ctx context.Context, scope store.TenantScope, id string) (store.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).GetByID(ctx, scope, id)
}

func (a testTemplateStore) Get(ctx context.Context, scope store.TenantScope) (store.DeliveryTemplate, error) {
	return store.NewDeliveryTemplateRepository(a.st).Get(ctx, scope)
}

type testRouteRuleStore struct{ st *store.Store }

func (a testRouteRuleStore) List(ctx context.Context, scope store.TenantScope) ([]store.RouteRule, error) {
	return store.NewRouteRuleRepository(a.st).List(ctx, scope)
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

func newTestShareService(t *testing.T, st *store.Store, key []byte, logger *slog.Logger) *Service {
	t.Helper()
	credentials := newTestCredentialResolver(t, st, key)
	chains := chain.NewService(testChainRecordStore{st}, testChainNodeResolver{st}, credentials, logger)
	return NewService(Deps{
		Shares:      testShareStore{st},
		Templates:   testTemplateStore{st},
		Rules:       testRouteRuleStore{st},
		Chains:      chains,
		Hosts:       host.NewService(hoststore.New(st)),
		Credentials: credentials,
		Logger:      logger,
	})
}

func newTestCredentialResolver(t *testing.T, st *store.Store, key []byte) credential.Resolver {
	t.Helper()
	box, err := secret.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return credentialstore.New(st, box)
}

func TestServiceRenderIntegration(t *testing.T) {
	s := openShareTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{ID: tenantID, Name: "Share Render", Slug: "share-render-" + tenantID[:8]}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	sources := store.NewSourceRepository(s)
	publicSource, err := sources.Create(ctx, scope, store.Source{
		Name: "public", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPublicFree, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	privateSource, err := sources.Create(ctx, scope, store.Source{
		Name: "private", Kind: "manual", Visibility: "private", TrustClass: "T1", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	const identityKey = "share-integration-identity"
	const secretKey = "share-integration-secret"
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(s), []byte(identityKey), []byte(secretKey), logger)
	publicContent := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@public-a.example.com:443?security=tls&type=tcp&sni=a.example.com#A",
		"vless://22222222-2222-2222-2222-222222222222@public-b.example.com:443?security=tls&type=tcp&sni=b.example.com#B",
	}, "\n")
	if _, err := ing.ImportContent(ctx, scope, publicSource.ID, publicContent); err != nil {
		t.Fatal(err)
	}
	privateContent := "vless://33333333-3333-3333-3333-333333333333@private.example.com:443?security=tls&type=tcp#P"
	if _, err := ing.ImportContent(ctx, scope, privateSource.ID, privateContent); err != nil {
		t.Fatal(err)
	}

	svc := newTestShareService(t, s, []byte(secretKey), logger)
	repo := store.NewShareRepository(s)
	newShare := func(format string, maxNodes int) *store.Share {
		t.Helper()
		sh, err := repo.Create(ctx, scope, store.CreateShareInput{
			Name:        "test",
			Expression:  "proto:vless",
			Format:      format,
			TokenHash:   strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
			TokenPrefix: "testpref",
			MaxNodes:    maxNodes,
		})
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}

	clashShare := newShare(store.ShareFormatClash, 10)
	doc, err := svc.Render(ctx, clashShare)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("clash node count = %d, want 2", doc.NodeCount)
	}
	if strings.Contains(string(doc.Content), "private.example.com") {
		t.Fatalf("private node leaked into clash output:\n%s", doc.Content)
	}
	parsed, _, err := protocol.ParseClashConfig(doc.Content)
	if err != nil {
		t.Fatalf("parse clash: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("clash proxies = %d", len(parsed))
	}
	again, err := svc.Render(ctx, clashShare)
	if err != nil {
		t.Fatal(err)
	}
	if again.ETag != doc.ETag {
		t.Fatalf("ETag changed between renders: %q != %q", doc.ETag, again.ETag)
	}

	singboxShare := newShare(store.ShareFormatSingBox, 10)
	singboxDoc, err := svc.Render(ctx, singboxShare)
	if err != nil {
		t.Fatal(err)
	}
	singboxNodes, _, err := protocol.ParseSingBoxConfig(singboxDoc.Content)
	if err != nil {
		t.Fatalf("parse sing-box: %v", err)
	}
	if len(singboxNodes) != 2 {
		t.Fatalf("sing-box outbounds = %d, want 2", len(singboxNodes))
	}

	// v2ray shares reuse the public-only node query; private nodes must never
	// appear in the decoded subscription body.
	v2rayShare := newShare(store.ShareFormatV2ray, 10)
	v2rayDoc, err := svc.Render(ctx, v2rayShare)
	if err != nil {
		t.Fatal(err)
	}
	if v2rayDoc.NodeCount != 2 {
		t.Fatalf("v2ray node count = %d, want 2", v2rayDoc.NodeCount)
	}
	decoded, err := base64.StdEncoding.DecodeString(string(v2rayDoc.Content))
	if err != nil {
		t.Fatalf("v2ray body does not decode: %v", err)
	}
	if strings.Contains(string(decoded), "private.example.com") {
		t.Fatalf("private node leaked into v2ray output:\n%s", decoded)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(decoded)), "\n") {
		if _, _, err := protocol.Parse(line); err != nil {
			t.Fatalf("v2ray line is not parseable: %v", err)
		}
	}

	// Blocking a public node must remove it on the next render.
	all, err := repo.ShareNodes(ctx, scope, "proto:vless", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	var blockID string
	for _, n := range all {
		if n.Server == "public-a.example.com" {
			blockID = n.ID
		}
	}
	if blockID == "" {
		t.Fatal("public-a node not found")
	}
	if err := store.NewTagRepository(s).ApplyManualTags(ctx, scope, blockID,
		[]store.TagKey{{Namespace: "flag", Value: "blocked"}}, nil); err != nil {
		t.Fatal(err)
	}
	blockedDoc, err := svc.Render(ctx, clashShare)
	if err != nil {
		t.Fatal(err)
	}
	if blockedDoc.NodeCount != 1 {
		t.Fatalf("node count after block = %d, want 1", blockedDoc.NodeCount)
	}
	if strings.Contains(string(blockedDoc.Content), "public-a.example.com") {
		t.Fatal("blocked node leaked into share output")
	}
	if blockedDoc.ETag == doc.ETag {
		t.Fatal("ETag did not change after node set changed")
	}

	// maxNodes truncates deterministically.
	limitedShare := newShare(store.ShareFormatLinks, 1)
	limited, err := svc.Render(ctx, limitedShare)
	if err != nil {
		t.Fatal(err)
	}
	if limited.NodeCount != 1 {
		t.Fatalf("limited node count = %d, want 1", limited.NodeCount)
	}
}

func TestServiceRenderHostsIntegration(t *testing.T) {
	s := openShareTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Share Hosts", Slug: "share-hosts-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	source, err := store.NewSourceRepository(s).Create(ctx, scope, store.Source{
		Name: "hosts", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPublicFree, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const secretKey = "share-hosts-secret"
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(s), []byte("share-hosts-identity"), []byte(secretKey), logger)
	if _, err := ing.ImportContent(ctx, scope, source.ID,
		"vless://11111111-1111-1111-1111-111111111111@share-node.example.com:443?security=tls&type=tcp#ShareNode"); err != nil {
		t.Fatal(err)
	}

	repo := store.NewShareRepository(s)
	newShare := func(format string) *store.Share {
		t.Helper()
		sh, err := repo.Create(ctx, scope, store.CreateShareInput{
			Name:       "hosts-" + format,
			Expression: "proto:vless",
			Format:     format,
			TokenHash:  strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
			MaxNodes:   10,
		})
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}
	clashShare := newShare(store.ShareFormatClash)
	singboxShare := newShare(store.ShareFormatSingBox)

	pool, err := store.NewPoolRepository(s).Create(ctx, scope, store.CreatePoolInput{
		Name: "Share Hosts Pool", Expression: "proto:vless", Strategy: store.PoolStrategySelect,
		MinTrustClass: "T1", MaxNodes: 10, ListenAddr: "127.0.0.1", ListenPort: 19300, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	hosts := store.NewHostRepository(s)
	mustCreate := func(in store.CreateHostInput) *store.HostEntry {
		t.Helper()
		h, err := hosts.Create(ctx, scope, in)
		if err != nil {
			t.Fatalf("create host %s: %v", in.Hostname, err)
		}
		return h
	}
	mustCreate(store.CreateHostInput{Hostname: "global.example.com", IP: "192.0.2.1", Scope: store.HostScopeGlobal, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.2", Scope: store.HostScopeGlobal, Enabled: true})
	scopedDup := mustCreate(store.CreateHostInput{Hostname: "dup.example.com", IP: "192.0.2.3", Scope: store.HostScopeShare, ScopeID: clashShare.ID, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "share.example.com", IP: "192.0.2.4", Scope: store.HostScopeShare, ScopeID: clashShare.ID, Enabled: true})
	mustCreate(store.CreateHostInput{Hostname: "off.example.com", IP: "192.0.2.5", Scope: store.HostScopeShare, ScopeID: clashShare.ID, Enabled: false})
	mustCreate(store.CreateHostInput{Hostname: "pool.example.com", IP: "192.0.2.6", Scope: store.HostScopePool, ScopeID: pool.ID, Enabled: true})

	svc := newTestShareService(t, s, []byte(secretKey), logger)
	renderClashHosts := func(sh *store.Share) (map[string]string, *Document) {
		t.Helper()
		doc, err := svc.Render(ctx, sh)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			Hosts map[string]string `yaml:"hosts"`
		}
		if err := yaml.Unmarshal(doc.Content, &parsed); err != nil {
			t.Fatalf("rendered share YAML does not parse: %v\n%s", err, doc.Content)
		}
		return parsed.Hosts, doc
	}

	got, first := renderClashHosts(clashShare)
	want := map[string]string{
		"global.example.com": "192.0.2.1",
		"dup.example.com":    "192.0.2.3",
		"share.example.com":  "192.0.2.4",
	}
	if !equalShareHostMaps(got, want) {
		t.Fatalf("clash share hosts = %v, want %v", got, want)
	}
	for _, forbidden := range []string{"pool.example.com", "off.example.com"} {
		if _, ok := got[forbidden]; ok {
			t.Fatalf("clash share leaked %s: %v", forbidden, got)
		}
	}

	// A second render is byte-stable, including hosts ordering.
	_, again := renderClashHosts(clashShare)
	if again.ETag != first.ETag {
		t.Fatalf("ETag changed between identical renders: %q != %q", again.ETag, first.ETag)
	}

	// Hosts are Clash-only in MVP; sing-box output must not gain a hosts field
	// or the hostnames as outbounds.
	singboxDoc, err := svc.Render(ctx, singboxShare)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(singboxDoc.Content), `"hosts"`) ||
		strings.Contains(string(singboxDoc.Content), "global.example.com") {
		t.Fatalf("sing-box share rendered hosts:\n%s", singboxDoc.Content)
	}

	// Removing the share-scoped override exposes the global value on the next
	// render and changes the validator.
	if err := hosts.Delete(ctx, scope, scopedDup.ID); err != nil {
		t.Fatal(err)
	}
	gotAfter, after := renderClashHosts(clashShare)
	if gotAfter["dup.example.com"] != "192.0.2.2" {
		t.Fatalf("dup after scoped delete = %q, want global 192.0.2.2", gotAfter["dup.example.com"])
	}
	if after.ETag == first.ETag {
		t.Fatal("ETag did not change after host overrides changed")
	}
}

func equalShareHostMaps(a, b map[string]string) bool {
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

func TestServiceRenderPaidOverrideIntegration(t *testing.T) {
	s := openShareTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(s)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Share Paid", Slug: "share-paid-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	sources := store.NewSourceRepository(s)
	freeSource, err := sources.Create(ctx, scope, store.Source{
		Name: "free", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPublicFree, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	paidSource, err := sources.Create(ctx, scope, store.Source{
		Name: "paid", Kind: "manual", Visibility: "public", TrustClass: "T1",
		Category: store.SourceCategoryPaidSubscription, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	const secretKey = "share-paid-secret"
	ing := ingest.NewServiceWithSecretKey(ingeststore.New(s), []byte("share-paid-identity"), []byte(secretKey), logger)
	if _, err := ing.ImportContent(ctx, scope, freeSource.ID,
		"vless://11111111-1111-1111-1111-111111111111@free.example.com:443?security=tls&type=tcp#Free"); err != nil {
		t.Fatal(err)
	}
	if _, err := ing.ImportContent(ctx, scope, paidSource.ID,
		"vless://22222222-2222-2222-2222-222222222222@paid.example.com:443?security=tls&type=tcp#Paid"); err != nil {
		t.Fatal(err)
	}

	repo := store.NewShareRepository(s)
	svc := newTestShareService(t, s, []byte(secretKey), logger)
	newShare := func(allowPaid bool) *store.Share {
		t.Helper()
		sh, err := repo.Create(ctx, scope, store.CreateShareInput{
			Name:        "paid-override",
			Expression:  "proto:vless",
			Format:      store.ShareFormatLinks,
			TokenHash:   strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
			TokenPrefix: "paidpref",
			MaxNodes:    10,
			AllowPaid:   allowPaid,
		})
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}

	// Default render stays fail closed.
	doc, err := svc.Render(ctx, newShare(false))
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 1 {
		t.Fatalf("default render node count = %d, want 1", doc.NodeCount)
	}
	if strings.Contains(string(doc.Content), "paid.example.com") {
		t.Fatalf("paid node leaked into default share:\n%s", doc.Content)
	}

	// The explicit override includes both sources; preview and public rendering
	// share this same path, so both observe the override.
	overridden := newShare(true)
	doc, err = svc.Render(ctx, overridden)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("allow-paid render node count = %d, want 2", doc.NodeCount)
	}
	if !strings.Contains(string(doc.Content), "paid.example.com") ||
		!strings.Contains(string(doc.Content), "free.example.com") {
		t.Fatalf("allow-paid render missing nodes:\n%s", doc.Content)
	}

	// Toggling the flag via Update changes the next render.
	enabled := true
	updated, err := repo.Update(ctx, scope, newShare(false).ID, store.UpdateShareInput{AllowPaid: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = svc.Render(ctx, updated)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeCount != 2 {
		t.Fatalf("updated render node count = %d, want 2", doc.NodeCount)
	}
}
