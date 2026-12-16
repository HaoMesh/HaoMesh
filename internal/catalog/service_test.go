package catalog

import (
	"context"
	"sync"
	"testing"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

type countingRepo struct {
	mu     sync.Mutex
	stats  int
	facets int
}

func (c *countingRepo) ListSources(context.Context, tenancy.Scope) ([]model.Source, error) {
	return nil, nil
}
func (c *countingRepo) CreateSource(context.Context, tenancy.Scope, model.Source) (*model.Source, error) {
	return nil, nil
}
func (c *countingRepo) GetSource(context.Context, tenancy.Scope, string) (*model.Source, error) {
	return nil, nil
}
func (c *countingRepo) UpdateSource(context.Context, tenancy.Scope, string, model.SourceUpdate) (*model.Source, error) {
	return nil, nil
}
func (c *countingRepo) DeleteSource(context.Context, tenancy.Scope, string) (int64, error) {
	return 0, nil
}
func (c *countingRepo) ApplyManualTags(context.Context, tenancy.Scope, string, []model.TagKey, []model.TagKey) error {
	return nil
}
func (c *countingRepo) ApplyManualTagsBulk(context.Context, tenancy.Scope, []string, []model.TagKey, []model.TagKey) error {
	return nil
}
func (c *countingRepo) SearchNodes(context.Context, tenancy.Scope, model.NodeSearchInput) (model.NodeSearchResult, error) {
	return model.NodeSearchResult{}, nil
}
func (c *countingRepo) NodeStats(context.Context, tenancy.Scope, string) (model.NodeStats, error) {
	c.mu.Lock()
	c.stats++
	c.mu.Unlock()
	return model.NodeStats{Total: 7}, nil
}
func (c *countingRepo) NodeFacets(context.Context, tenancy.Scope, string) (model.NodeFacets, error) {
	c.mu.Lock()
	c.facets++
	c.mu.Unlock()
	return model.NodeFacets{}, nil
}
func (c *countingRepo) NodeGroups(context.Context, tenancy.Scope, string, model.NodeGroupKey) (model.NodeGroups, error) {
	return model.NodeGroups{}, nil
}
func (c *countingRepo) GetNode(context.Context, tenancy.Scope, string) (*model.Node, error) {
	return nil, nil
}
func (c *countingRepo) UpdateNode(context.Context, tenancy.Scope, string, model.UpdateNodeInput) (*model.Node, error) {
	return nil, nil
}
func (c *countingRepo) SetNodeEnabledBulk(context.Context, tenancy.Scope, []string, bool) (int, error) {
	return 0, nil
}
func (c *countingRepo) ListIngestErrors(context.Context, tenancy.Scope, string, int) ([]model.IngestError, error) {
	return nil, nil
}

func TestNodeSummaryCacheAndInvalidation(t *testing.T) {
	repo := &countingRepo{}
	svc := NewServiceWithTTL(repo, time.Minute)
	scope := tenancy.Scope{TenantID: "t1"}
	ctx := context.Background()

	for range 4 {
		if _, err := svc.NodeStats(ctx, scope, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.NodeFacets(ctx, scope, ""); err != nil {
			t.Fatal(err)
		}
	}
	if repo.stats != 1 || repo.facets != 1 {
		t.Fatalf("stats=%d facets=%d, want 1/1", repo.stats, repo.facets)
	}

	if _, err := svc.SetNodeEnabledBulk(ctx, scope, []string{"x"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NodeStats(ctx, scope, ""); err != nil {
		t.Fatal(err)
	}
	if repo.stats != 2 {
		t.Fatalf("stats after invalidation=%d, want 2", repo.stats)
	}
}

func TestNodeSummaryCacheSeparatesQueries(t *testing.T) {
	repo := &countingRepo{}
	svc := NewServiceWithTTL(repo, time.Minute)
	scope := tenancy.Scope{TenantID: "t1"}
	ctx := context.Background()
	if _, err := svc.NodeStats(ctx, scope, "country:JP"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NodeStats(ctx, scope, "country:US"); err != nil {
		t.Fatal(err)
	}
	if repo.stats != 2 {
		t.Fatalf("stats=%d, want 2 (distinct q)", repo.stats)
	}
}
