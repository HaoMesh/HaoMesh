// Package host is the application service for tenant-scoped DNS overrides.
//
// A host entry pins a hostname to a fixed IPv4/IPv6 address for rendered
// gateway and subscription configs. Validation lives in the store package so
// the persistence layer cannot be bypassed; this service adds the resolution
// semantics used by pool previews and public shares.
//
// MVP scope: hosts are emitted only into Clash/Mihomo YAML. sing-box JSON,
// base64 and raw link formats are unchanged.
package host

import (
	"context"
	"fmt"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

// Repository is the persistence port for host overrides.
type Repository interface {
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateHostInput) (*model.HostEntry, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateHostInput) (*model.HostEntry, error)
	List(ctx context.Context, scope tenancy.Scope) ([]model.HostEntry, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	EffectiveHosts(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error)
	UpsertGlobalByHostname(ctx context.Context, scope tenancy.Scope, in model.CreateHostInput) (*model.HostEntry, bool, error)
}

// Service resolves and manages host overrides through its repository port.
type Service struct {
	repo Repository
}

// Resolver is the host-override port used by delivery services.
type Resolver interface {
	Effective(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error)
}

var _ Resolver = (*Service)(nil)

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.CreateHostInput) (*model.HostEntry, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, scope, in)
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateHostInput) (*model.HostEntry, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, scope, id, in)
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.HostEntry, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, scope)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.repo.Delete(ctx, scope, id)
}
func (s *Service) UpsertGlobalByHostname(ctx context.Context, scope tenancy.Scope, in model.CreateHostInput) (*model.HostEntry, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	return s.repo.UpsertGlobalByHostname(ctx, scope, in)
}

// Effective resolves enabled global hosts plus the enabled hosts bound to the
// given pool or share. Scoped entries override global entries with the same
// hostname. Callers must pass the target's stored ID; the repository still
// scopes the query by tenant.
func (s *Service) Effective(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.repo.EffectiveHosts(ctx, scope, kind, scopeID)
}

type resolverRepo interface {
	EffectiveResolvers(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error)
}

// EffectiveResolvers returns per-domain custom DoH/DNS overrides bound to the
// pool, share, or global scope.
func (s *Service) EffectiveResolvers(ctx context.Context, scope tenancy.Scope, kind, scopeID string) (map[string]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if ext, ok := s.repo.(resolverRepo); ok {
		return ext.EffectiveResolvers(ctx, scope, kind, scopeID)
	}
	return nil, nil
}

func (s *Service) ready() error {
	if s == nil || s.repo == nil {
		return fmt.Errorf("host: repository is not configured")
	}
	return nil
}

// NormalizeHostname validates and lowercases a DNS name.
func NormalizeHostname(raw string) (string, error) {
	return model.NormalizeHostname(raw)
}

// NormalizeIP parses and canonicalizes an IPv4/IPv6 literal.
func NormalizeIP(raw string) (string, error) {
	return model.NormalizeHostIP(raw)
}

// ValidateScope checks the scope/scopeId pairing without touching the database.
func ValidateScope(scope, scopeID string) error {
	return model.ValidateHostScope(scope, scopeID)
}

// ValidateNote rejects control characters in a host note.
func ValidateNote(note string) error {
	return model.ValidateHostNote(note)
}
