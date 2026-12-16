// Package catalog is the application service for sources, nodes and ingest errors.
package catalog

import (
	"context"
	"sync"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// DefaultSummaryCacheTTL bounds reuse of the expensive node summary scans.
// Probe/ingest workers write nodes outside this process, so a short TTL is the
// only safe invalidation; local mutations drop the cache immediately.
const (
	DefaultSummaryCacheTTL = 5 * time.Second
	// maxSummaryCacheEntries keeps the per-tenant query cache bounded when a
	// caller enumerates many distinct q expressions.
	maxSummaryCacheEntries = 128
)

type Repository interface {
	ListSources(ctx context.Context, scope tenancy.Scope) ([]model.Source, error)
	CreateSource(ctx context.Context, scope tenancy.Scope, source model.Source) (*model.Source, error)
	GetSource(ctx context.Context, scope tenancy.Scope, id string) (*model.Source, error)
	UpdateSource(ctx context.Context, scope tenancy.Scope, id string, in model.SourceUpdate) (*model.Source, error)
	DeleteSource(ctx context.Context, scope tenancy.Scope, id string) (int64, error)
	ApplyManualTags(ctx context.Context, scope tenancy.Scope, nodeID string, add, remove []model.TagKey) error
	ApplyManualTagsBulk(ctx context.Context, scope tenancy.Scope, nodeIDs []string, add, remove []model.TagKey) error
	SearchNodes(ctx context.Context, scope tenancy.Scope, in model.NodeSearchInput) (model.NodeSearchResult, error)
	NodeStats(ctx context.Context, scope tenancy.Scope, q string) (model.NodeStats, error)
	NodeFacets(ctx context.Context, scope tenancy.Scope, q string) (model.NodeFacets, error)
	NodeGroups(ctx context.Context, scope tenancy.Scope, q string, groupBy model.NodeGroupKey) (model.NodeGroups, error)
	GetNode(ctx context.Context, scope tenancy.Scope, id string) (*model.Node, error)
	UpdateNode(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateNodeInput) (*model.Node, error)
	SetNodeEnabledBulk(ctx context.Context, scope tenancy.Scope, ids []string, enabled bool) (int, error)
	ListIngestErrors(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]model.IngestError, error)
}

type statsEntry struct {
	value   model.NodeStats
	expires time.Time
}

type facetsEntry struct {
	value   model.NodeFacets
	expires time.Time
}

type Service struct {
	repo Repository
	ttl  time.Duration

	mu     sync.RWMutex
	stats  map[string]statsEntry
	facets map[string]facetsEntry
}

func NewService(repo Repository) *Service {
	return NewServiceWithTTL(repo, DefaultSummaryCacheTTL)
}

func NewServiceWithTTL(repo Repository, ttl time.Duration) *Service {
	if ttl < 0 {
		ttl = 0
	}
	return &Service{
		repo:   repo,
		ttl:    ttl,
		stats:  make(map[string]statsEntry),
		facets: make(map[string]facetsEntry),
	}
}

func summaryKey(scope tenancy.Scope, q string) string {
	return scope.TenantID + "\x00" + q
}

func (s *Service) invalidate(scope tenancy.Scope) {
	if s.ttl == 0 {
		return
	}
	prefix := scope.TenantID + "\x00"
	s.mu.Lock()
	for key := range s.stats {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(s.stats, key)
		}
	}
	for key := range s.facets {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(s.facets, key)
		}
	}
	s.mu.Unlock()
}

func (s *Service) ListSources(ctx context.Context, scope tenancy.Scope) ([]model.Source, error) {
	return s.repo.ListSources(ctx, scope)
}
func (s *Service) CreateSource(ctx context.Context, scope tenancy.Scope, source model.Source) (*model.Source, error) {
	return s.repo.CreateSource(ctx, scope, source)
}
func (s *Service) GetSource(ctx context.Context, scope tenancy.Scope, id string) (*model.Source, error) {
	return s.repo.GetSource(ctx, scope, id)
}
func (s *Service) UpdateSource(ctx context.Context, scope tenancy.Scope, id string, in model.SourceUpdate) (*model.Source, error) {
	out, err := s.repo.UpdateSource(ctx, scope, id, in)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}
func (s *Service) DeleteSource(ctx context.Context, scope tenancy.Scope, id string) (int64, error) {
	out, err := s.repo.DeleteSource(ctx, scope, id)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}
func (s *Service) ApplyManualTags(ctx context.Context, scope tenancy.Scope, nodeID string, add, remove []model.TagKey) error {
	err := s.repo.ApplyManualTags(ctx, scope, nodeID, add, remove)
	if err == nil {
		s.invalidate(scope)
	}
	return err
}
func (s *Service) ApplyManualTagsBulk(ctx context.Context, scope tenancy.Scope, nodeIDs []string, add, remove []model.TagKey) error {
	err := s.repo.ApplyManualTagsBulk(ctx, scope, nodeIDs, add, remove)
	if err == nil {
		s.invalidate(scope)
	}
	return err
}
func (s *Service) SearchNodes(ctx context.Context, scope tenancy.Scope, in model.NodeSearchInput) (model.NodeSearchResult, error) {
	if !in.WithTotal {
		return s.repo.SearchNodes(ctx, scope, in)
	}
	// The list's total is exactly NodeStats.Total for the same q. Reuse the
	// cached summary instead of running a second count scan; the nodes page
	// requests /nodes/stats immediately after the list anyway.
	stats, err := s.NodeStats(ctx, scope, in.Query)
	if err != nil {
		return model.NodeSearchResult{}, err
	}
	in.WithTotal = false
	result, err := s.repo.SearchNodes(ctx, scope, in)
	if err != nil {
		return model.NodeSearchResult{}, err
	}
	total := stats.Total
	result.Total = &total
	return result, nil
}

// NodeStats caches the tenant/q summary for a short TTL. The nodes page calls
// it alongside the list and facets on every filter change; without the cache
// each interaction re-scans the same filtered set two or three times.
func (s *Service) NodeStats(ctx context.Context, scope tenancy.Scope, q string) (model.NodeStats, error) {
	key := summaryKey(scope, q)
	if s.ttl > 0 {
		s.mu.RLock()
		entry, ok := s.stats[key]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expires) {
			return entry.value, nil
		}
	}
	value, err := s.repo.NodeStats(ctx, scope, q)
	if err != nil {
		return value, err
	}
	if s.ttl > 0 {
		s.mu.Lock()
		if len(s.stats) >= maxSummaryCacheEntries {
			s.stats = make(map[string]statsEntry)
		}
		s.stats[key] = statsEntry{value: value, expires: time.Now().Add(s.ttl)}
		s.mu.Unlock()
	}
	return value, nil
}

func (s *Service) NodeFacets(ctx context.Context, scope tenancy.Scope, q string) (model.NodeFacets, error) {
	key := summaryKey(scope, q)
	if s.ttl > 0 {
		s.mu.RLock()
		entry, ok := s.facets[key]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expires) {
			return entry.value, nil
		}
	}
	value, err := s.repo.NodeFacets(ctx, scope, q)
	if err != nil {
		return value, err
	}
	if s.ttl > 0 {
		s.mu.Lock()
		if len(s.facets) >= maxSummaryCacheEntries {
			s.facets = make(map[string]facetsEntry)
		}
		s.facets[key] = facetsEntry{value: value, expires: time.Now().Add(s.ttl)}
		s.mu.Unlock()
	}
	return value, nil
}

func (s *Service) NodeGroups(ctx context.Context, scope tenancy.Scope, q string, groupBy model.NodeGroupKey) (model.NodeGroups, error) {
	return s.repo.NodeGroups(ctx, scope, q, groupBy)
}
func (s *Service) GetNode(ctx context.Context, scope tenancy.Scope, id string) (*model.Node, error) {
	return s.repo.GetNode(ctx, scope, id)
}
func (s *Service) UpdateNode(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateNodeInput) (*model.Node, error) {
	out, err := s.repo.UpdateNode(ctx, scope, id, in)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}
func (s *Service) SetNodeEnabledBulk(ctx context.Context, scope tenancy.Scope, ids []string, enabled bool) (int, error) {
	out, err := s.repo.SetNodeEnabledBulk(ctx, scope, ids, enabled)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}
func (s *Service) ListIngestErrors(ctx context.Context, scope tenancy.Scope, sourceID string, limit int) ([]model.IngestError, error) {
	return s.repo.ListIngestErrors(ctx, scope, sourceID, limit)
}
