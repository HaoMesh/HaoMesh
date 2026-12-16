// Package detectionplans is the application service for the detection target
// catalog (unlock, region, ip_profile and latency targets). The legacy
// detection_plans table and plan runner are no longer exposed; the node
// inspection center is the supported inspection workflow.
package detectionplans

import (
	"context"
	"sync"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// DefaultEffectiveTargetsTTL bounds how long a tenant's effective target set
// may be reused. It is deliberately short: target edits invalidate the cache
// in-process, while the TTL covers mutations made by other processes.
const DefaultEffectiveTargetsTTL = 30 * time.Second

type TargetStore interface {
	EffectiveByCategory(ctx context.Context, scope tenancy.Scope) (map[string][]model.DetectionTargetConfig, map[string]bool, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateDetectionTargetInput) (model.DetectionTargetConfig, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	ResetCategory(ctx context.Context, scope tenancy.Scope, category string) error
	UpsertByCategoryName(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, bool, error)
	ListCustom(ctx context.Context, scope tenancy.Scope) ([]model.DetectionTargetConfig, error)
}

type cachedTargets struct {
	grouped      map[string][]model.DetectionTargetConfig
	usingBuiltin map[string]bool
	expires      time.Time
}

type Service struct {
	targets TargetStore
	ttl     time.Duration

	mu    sync.RWMutex
	cache map[string]cachedTargets
}

func NewService(targets TargetStore) *Service {
	return NewServiceWithTTL(targets, DefaultEffectiveTargetsTTL)
}

func NewServiceWithTTL(targets TargetStore, ttl time.Duration) *Service {
	if ttl < 0 {
		ttl = 0
	}
	return &Service{targets: targets, ttl: ttl, cache: make(map[string]cachedTargets)}
}

// EffectiveTargets returns the tenant's merged custom/builtin target catalog.
// Node inspections call it once per node, so every hit after the first within
// the TTL is served from memory instead of re-scanning detection_target_configs.
func (s *Service) EffectiveTargets(ctx context.Context, scope tenancy.Scope) (map[string][]model.DetectionTargetConfig, map[string]bool, error) {
	key := scope.TenantID
	if s.ttl > 0 {
		s.mu.RLock()
		entry, ok := s.cache[key]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expires) {
			return entry.grouped, entry.usingBuiltin, nil
		}
	}
	grouped, usingBuiltin, err := s.targets.EffectiveByCategory(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	if s.ttl > 0 {
		s.mu.Lock()
		s.cache[key] = cachedTargets{grouped: grouped, usingBuiltin: usingBuiltin, expires: time.Now().Add(s.ttl)}
		s.mu.Unlock()
	}
	return grouped, usingBuiltin, nil
}

func (s *Service) invalidate(scope tenancy.Scope) {
	if s.ttl == 0 {
		return
	}
	s.mu.Lock()
	delete(s.cache, scope.TenantID)
	s.mu.Unlock()
}

func (s *Service) CreateTarget(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	out, err := s.targets.Create(ctx, scope, in)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}

func (s *Service) UpdateTarget(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateDetectionTargetInput) (model.DetectionTargetConfig, error) {
	out, err := s.targets.Update(ctx, scope, id, in)
	if err == nil {
		s.invalidate(scope)
	}
	return out, err
}

func (s *Service) DeleteTarget(ctx context.Context, scope tenancy.Scope, id string) error {
	err := s.targets.Delete(ctx, scope, id)
	if err == nil {
		s.invalidate(scope)
	}
	return err
}

func (s *Service) ResetTargetCategory(ctx context.Context, scope tenancy.Scope, category string) error {
	err := s.targets.ResetCategory(ctx, scope, category)
	if err == nil {
		s.invalidate(scope)
	}
	return err
}

func (s *Service) UpsertTargetByCategoryName(ctx context.Context, scope tenancy.Scope, in model.CreateDetectionTargetInput) (model.DetectionTargetConfig, bool, error) {
	out, created, err := s.targets.UpsertByCategoryName(ctx, scope, in)
	if err == nil {
		s.invalidate(scope)
	}
	return out, created, err
}

func (s *Service) ListCustomTargets(ctx context.Context, scope tenancy.Scope) ([]model.DetectionTargetConfig, error) {
	return s.targets.ListCustom(ctx, scope)
}
