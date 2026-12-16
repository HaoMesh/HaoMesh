package chain

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"nodehub/internal/credential"
	credentialstore "nodehub/internal/credential/storeadapter"
	"nodehub/internal/secret"
	"nodehub/internal/store"
)

const chainTestKey = "chain-service-test-secret-key"

type chainFixture struct {
	store *store.Store
	pool  *pgxpool.Pool
	scope store.TenantScope
	box   *secret.Box
}

func newChainFixture(t *testing.T) *chainFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("open fixture pool: %v", err)
	}
	t.Cleanup(pool.Close)

	tenantID := uuid.NewString()
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID: tenantID, Name: "Chain Service", Slug: "chain-svc-" + tenantID[:8],
	}); err != nil {
		t.Fatal(err)
	}
	scope := store.TenantScope{TenantID: tenantID}
	t.Cleanup(func() { _ = tenants.Delete(context.Background(), scope) })

	box, err := secret.New([]byte(chainTestKey))
	if err != nil {
		t.Fatal(err)
	}
	return &chainFixture{store: st, pool: pool, scope: scope, box: box}
}

type chainNodeOpts struct {
	Server      string
	DisplayName string
	Visibility  string
	Trust       string
	Tier        string
	Score       float64
	Tags        []string
	Secret      bool
	WrongKey    bool
	Credential  string
}

func (f *chainFixture) node(t *testing.T, o chainNodeOpts) string {
	t.Helper()
	if o.Visibility == "" {
		o.Visibility = "private"
	}
	if o.Trust == "" {
		o.Trust = "T2"
	}
	if o.Tier == "" {
		o.Tier = "good"
	}
	if o.Tags == nil {
		o.Tags = []string{}
	}
	if o.Credential == "" {
		o.Credential = uuid.NewString()
	}
	id := uuid.NewString()
	_, err := f.pool.Exec(context.Background(),
		`INSERT INTO nodes
		 (id, tenant_id, identity_hash, protocol, server, port, display_name,
		  visibility, trust_class, tier, score, enabled, tag_keys)
		 VALUES ($1,$2,$3,'vless',$4,443,$5,$6,$7,$8,$9,true,$10)`,
		id, f.scope.TenantID, id, o.Server, o.DisplayName, o.Visibility,
		o.Trust, o.Tier, o.Score, o.Tags)
	if err != nil {
		t.Fatalf("insert node: %v", err)
	}
	if o.Secret {
		box := f.box
		if o.WrongKey {
			box, err = secret.New([]byte("a-completely-different-key"))
			if err != nil {
				t.Fatal(err)
			}
		}
		plain, err := json.Marshal(credential.Set{UUID: o.Credential})
		if err != nil {
			t.Fatal(err)
		}
		fingerprint := "fp-" + id
		ct, nonce, version, err := box.Seal(plain, secret.CredentialAssociatedData(f.scope.TenantID, fingerprint))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.NewNodeSecretRepository(f.store).Upsert(context.Background(), f.scope, store.NodeSecret{
			NodeID: id, Ciphertext: ct, Nonce: nonce, KeyVersion: version,
			CredentialFingerprint: fingerprint,
		}); err != nil {
			t.Fatalf("store node secret: %v", err)
		}
	}
	return id
}

func (f *chainFixture) chain(t *testing.T, expressions ...string) *store.Chain {
	t.Helper()
	hops := make([]store.CreateChainHopInput, 0, len(expressions))
	for _, expr := range expressions {
		hops = append(hops, store.CreateChainHopInput{Expression: expr})
	}
	ch, err := store.NewChainRepository(f.store).Create(context.Background(), f.scope, store.CreateChainInput{
		Name: "chain-" + uuid.NewString()[:8], Enabled: true, Hops: hops,
	})
	if err != nil {
		t.Fatalf("create chain: %v", err)
	}
	return ch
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

type testNodeResolver struct {
	st *store.Store
}

func (r testNodeResolver) ResolveNode(ctx context.Context, scope store.TenantScope, expression string) (*store.ProbeNode, error) {
	return store.NewChainRepository(r.st).ResolveNode(ctx, scope, expression)
}

func (r testNodeResolver) ListProbeResults(ctx context.Context, scope store.TenantScope, nodeID string, limit int) ([]store.ProbeResult, error) {
	return store.NewProbeRepository(r.st).ListProbeResults(ctx, scope, nodeID, limit)
}

func newTestCredentialResolver(t *testing.T, st *store.Store, key []byte) credential.Resolver {
	t.Helper()
	box, err := secret.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return credentialstore.New(st, box)
}

func TestServicePreviewIntegration(t *testing.T) {
	f := newChainFixture(t)
	entry := f.node(t, chainNodeOpts{
		Server: "entry.example.com", DisplayName: "Entry", Trust: "T2", Tier: "good",
		Secret: true, Visibility: "private",
	})
	relay := f.node(t, chainNodeOpts{
		Server: "relay.example.com", DisplayName: "Relay", Trust: "T1", Tier: "probation",
		Secret: true, Visibility: "public",
	})
	exit := f.node(t, chainNodeOpts{
		Server: "exit.example.com", DisplayName: "Exit", Trust: "T3", Tier: "flaky",
		Secret: true, Visibility: "public",
	})
	ch := f.chain(t, "Entry", "Relay", "Exit")
	svc := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil)

	preview, err := svc.Preview(context.Background(), ch)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.NodeCount != 3 || len(preview.Hops) != 3 {
		t.Fatalf("preview = %+v", preview)
	}
	if preview.TrustClass != "T3" {
		t.Fatalf("trust class = %q, want T3 (worst hop)", preview.TrustClass)
	}
	wantServers := []string{"entry.example.com", "relay.example.com", "exit.example.com"}
	wantIDs := []string{entry, relay, exit}
	wantRoles := []string{store.ChainRoleEntry, store.ChainRoleRelay, store.ChainRoleExit}
	for i, hop := range preview.Hops {
		if hop.Position != i+1 || hop.Role != wantRoles[i] {
			t.Fatalf("hop %d = %+v", i, hop)
		}
		if hop.Server != wantServers[i] || hop.NodeID != wantIDs[i] {
			t.Fatalf("hop %d node = %+v, want %s", i, hop, wantServers[i])
		}
		if hop.NodeName == "" || hop.Tier == "" || hop.TrustClass == "" {
			t.Fatalf("hop %d metadata incomplete: %+v", i, hop)
		}
	}
	if got := strings.Count(string(preview.Content), "dialer-proxy:"); got != 2 {
		t.Fatalf("dialer-proxy count = %d, want 2\n%s", got, preview.Content)
	}
	if !strings.Contains(string(preview.Content), "MATCH,chain-") {
		t.Fatalf("MATCH rule missing:\n%s", preview.Content)
	}
	if preview.CreatedAt.IsZero() {
		t.Fatal("preview createdAt is zero")
	}

	// The entry hop is private; it must still be selected.
	if preview.Hops[0].NodeID != entry {
		t.Fatalf("private entry node was not selected")
	}

	// Repeated renders are byte-identical (stable proxy names).
	again, err := svc.Preview(context.Background(), ch)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Content) != string(preview.Content) {
		t.Fatal("chain preview is not deterministic")
	}
}

func TestServiceLoopIntegration(t *testing.T) {
	f := newChainFixture(t)
	f.node(t, chainNodeOpts{Server: "loop.example.com", DisplayName: "Loop", Secret: true})
	ch := f.chain(t, "Loop", "Loop")

	_, err := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch)
	if !errors.Is(err, ErrLoop) {
		t.Fatalf("preview = %v, want ErrLoop", err)
	}
}

func TestServiceEmptyHopIntegration(t *testing.T) {
	f := newChainFixture(t)
	f.node(t, chainNodeOpts{Server: "only.example.com", DisplayName: "Only", Secret: true})
	ch := f.chain(t, "Only", "NoSuchNode")

	_, err := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch)
	if !errors.Is(err, ErrEmptyHop) {
		t.Fatalf("preview = %v, want ErrEmptyHop", err)
	}
}

func TestServiceExcludesUnrenderableNodesIntegration(t *testing.T) {
	f := newChainFixture(t)
	f.node(t, chainNodeOpts{
		Server: "blocked.example.com", DisplayName: "Pick", Tier: "core", Score: 100,
		Tags: []string{"flag:blocked"}, Secret: true,
	})
	f.node(t, chainNodeOpts{
		Server: "dead.example.com", DisplayName: "Pick", Tier: "dead", Score: 100, Secret: true,
	})
	f.node(t, chainNodeOpts{
		Server: "good.example.com", DisplayName: "Pick", Tier: "good", Score: 10, Secret: true,
	})
	ch := f.chain(t, "Pick", "Pick-other")

	// The second selector matches nothing, so the chain is empty.
	_, err := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch)
	if !errors.Is(err, ErrEmptyHop) {
		t.Fatalf("preview = %v, want ErrEmptyHop for the unmatched second hop", err)
	}

	// Two different expressions both target the same renderable node -> loop.
	ch2 := f.chain(t, "Pick", "good.example.com")
	_, err = NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch2)
	if !errors.Is(err, ErrLoop) {
		t.Fatalf("preview = %v, want ErrLoop (blocked/dead excluded, only good node matches)", err)
	}
}

func TestServiceMissingSecretIntegration(t *testing.T) {
	f := newChainFixture(t)
	f.node(t, chainNodeOpts{Server: "nonsecret.example.com", DisplayName: "NoSecret", Secret: false})
	f.node(t, chainNodeOpts{Server: "withsecret.example.com", DisplayName: "WithSecret", Secret: true})
	ch := f.chain(t, "NoSecret", "WithSecret")

	_, err := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch)
	if !errors.Is(err, ErrUnresolvable) {
		t.Fatalf("preview = %v, want ErrUnresolvable", err)
	}
	if strings.Contains(err.Error(), "nonsecret.example.com") {
		t.Fatalf("error leaks node details: %v", err)
	}
}

func TestServiceInvalidSecretDoesNotLeakIntegration(t *testing.T) {
	f := newChainFixture(t)
	const credential = "11111111-2222-3333-4444-555555555555"
	f.node(t, chainNodeOpts{
		Server: "wrongkey.example.com", DisplayName: "WrongKey",
		Secret: true, WrongKey: true, Credential: credential,
	})
	f.node(t, chainNodeOpts{Server: "ok.example.com", DisplayName: "OK", Secret: true})
	ch := f.chain(t, "WrongKey", "OK")

	_, err := NewService(testChainRecordStore{f.store}, testNodeResolver{f.store}, newTestCredentialResolver(t, f.store, []byte(chainTestKey)), nil).Preview(context.Background(), ch)
	if !errors.Is(err, ErrUnresolvable) {
		t.Fatalf("preview = %v, want ErrUnresolvable", err)
	}
	if strings.Contains(err.Error(), credential) || strings.Contains(err.Error(), "ok.example.com") {
		t.Fatalf("error leaks credential or node details: %v", err)
	}
}
