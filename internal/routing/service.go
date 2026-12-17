package routing

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"haomesh/internal/dnsname"
	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// ErrInvalidInput wraps tester input validation failures.
var ErrInvalidInput = errors.New("invalid routing test input")

// RuleSource reads enabled route rules in evaluation order.
type RuleSource interface {
	ListEnabled(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error)
}

// RecordStore manages route rule records.
type RecordStore interface {
	List(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRule, error)
	Create(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, error)
	CreateBatch(ctx context.Context, scope tenancy.Scope, in []model.CreateRouteRuleInput) (int, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleInput) (*model.RouteRule, error)
	Reorder(ctx context.Context, scope tenancy.Scope, items []model.RouteRulePriority) ([]model.RouteRule, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	UpsertByName(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, bool, error)
	ListByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error)
	ListEnabledByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error)
	ListRuleSets(ctx context.Context, scope tenancy.Scope) ([]model.RouteRuleSet, error)
	GetRuleSet(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRuleSet, error)
	CreateRuleSet(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleSetInput) (*model.RouteRuleSet, error)
	UpdateRuleSet(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleSetInput) (*model.RouteRuleSet, error)
	DeleteRuleSet(ctx context.Context, scope tenancy.Scope, id string) error
}

// Service reads tenant route rules and evaluates a synthetic destination. It
// never writes.
type Service struct {
	rules   RuleSource
	records RecordStore
}

func NewService(rules RuleSource, records RecordStore) *Service {
	return &Service{rules: rules, records: records}
}

func (s *Service) ListEnabled(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error) {
	if s == nil || s.rules == nil {
		return nil, ErrInvalidInput
	}
	return s.rules.ListEnabled(ctx, scope)
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.List(ctx, scope)
}

func (s *Service) Get(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.Get(ctx, scope, id)
}

func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.Create(ctx, scope, in)
}

// CreateBatch writes many rules in one transaction; see RecordStore.
func (s *Service) CreateBatch(ctx context.Context, scope tenancy.Scope, in []model.CreateRouteRuleInput) (int, error) {
	if s == nil || s.records == nil {
		return 0, ErrInvalidInput
	}
	return s.records.CreateBatch(ctx, scope, in)
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleInput) (*model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.Update(ctx, scope, id, in)
}

func (s *Service) Reorder(ctx context.Context, scope tenancy.Scope, items []model.RouteRulePriority) ([]model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.Reorder(ctx, scope, items)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	if s == nil || s.records == nil {
		return ErrInvalidInput
	}
	return s.records.Delete(ctx, scope, id)
}

func (s *Service) UpsertByName(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleInput) (*model.RouteRule, bool, error) {
	if s == nil || s.records == nil {
		return nil, false, ErrInvalidInput
	}
	return s.records.UpsertByName(ctx, scope, in)
}

func (s *Service) ListByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.ListByRuleSet(ctx, scope, ruleSetID)
}

func (s *Service) ListEnabledByRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string) ([]model.RouteRule, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.ListEnabledByRuleSet(ctx, scope, ruleSetID)
}

func (s *Service) ListRuleSets(ctx context.Context, scope tenancy.Scope) ([]model.RouteRuleSet, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.ListRuleSets(ctx, scope)
}

func (s *Service) GetRuleSet(ctx context.Context, scope tenancy.Scope, id string) (*model.RouteRuleSet, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.GetRuleSet(ctx, scope, id)
}

func (s *Service) CreateRuleSet(ctx context.Context, scope tenancy.Scope, in model.CreateRouteRuleSetInput) (*model.RouteRuleSet, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.CreateRuleSet(ctx, scope, in)
}

func (s *Service) UpdateRuleSet(ctx context.Context, scope tenancy.Scope, id string, in model.UpdateRouteRuleSetInput) (*model.RouteRuleSet, error) {
	if s == nil || s.records == nil {
		return nil, ErrInvalidInput
	}
	return s.records.UpdateRuleSet(ctx, scope, id, in)
}

func (s *Service) DeleteRuleSet(ctx context.Context, scope tenancy.Scope, id string) error {
	if s == nil || s.records == nil {
		return ErrInvalidInput
	}
	return s.records.DeleteRuleSet(ctx, scope, id)
}

// Test validates the input, loads enabled rules in evaluation order and returns
// the first match. A request with no inputs is rejected. Unknown rules are
// still skipped by Evaluate rather than capturing traffic.
func (s *Service) Test(ctx context.Context, scope tenancy.Scope, in Input) (Result, error) {
	if err := ValidateInput(in); err != nil {
		return Result{}, err
	}
	rules, err := s.rules.ListEnabled(ctx, scope)
	if err != nil {
		return Result{}, err
	}
	return Evaluate(rules, in), nil
}

// TestInRuleSet is Test scoped to a single rule set. An empty ruleSetID falls
// back to the tenant-wide rule set used by Test.
func (s *Service) TestInRuleSet(ctx context.Context, scope tenancy.Scope, ruleSetID string, in Input) (Result, error) {
	if s == nil {
		return Result{}, ErrInvalidInput
	}
	if ruleSetID == "" {
		return s.Test(ctx, scope, in)
	}
	if err := ValidateInput(in); err != nil {
		return Result{}, err
	}
	if s.records == nil {
		return Result{}, ErrInvalidInput
	}
	rules, err := s.records.ListEnabledByRuleSet(ctx, scope, ruleSetID)
	if err != nil {
		return Result{}, err
	}
	return Evaluate(rules, in), nil
}

// ValidateInput requires at least one destination field and rejects malformed
// values. Domain uses the same DNS-name rules as host overrides (lowercase,
// no wildcard, no trailing dot, no port).
func ValidateInput(in Input) error {
	if in.Domain == "" && in.IP == "" && in.Port == nil && in.Country == "" && len(in.Geosite) == 0 && in.SourceIP == "" {
		return fmt.Errorf("%w: at least one of domain, ip, port, country, geosite or sourceIp is required", ErrInvalidInput)
	}
	if in.Domain != "" {
		if _, err := dnsname.Normalize(in.Domain); err != nil {
			return fmt.Errorf("%w: domain: %v", ErrInvalidInput, err)
		}
	}
	if in.IP != "" {
		if in.IP != strings.TrimSpace(in.IP) || net.ParseIP(in.IP) == nil {
			return fmt.Errorf("%w: ip must be an IPv4 or IPv6 address", ErrInvalidInput)
		}
	}
	if in.Port != nil && (*in.Port < 1 || *in.Port > 65535) {
		return fmt.Errorf("%w: port must be between 1 and 65535", ErrInvalidInput)
	}
	if in.Country != "" {
		country := strings.ToUpper(strings.TrimSpace(in.Country))
		if len(country) != 2 {
			return fmt.Errorf("%w: country must be a two-letter code", ErrInvalidInput)
		}
	}
	for _, category := range in.Geosite {
		if strings.TrimSpace(category) == "" {
			return fmt.Errorf("%w: geosite entries must not be empty", ErrInvalidInput)
		}
	}
	if in.SourceIP != "" {
		if in.SourceIP != strings.TrimSpace(in.SourceIP) || net.ParseIP(in.SourceIP) == nil {
			return fmt.Errorf("%w: sourceIp must be an IPv4 or IPv6 address", ErrInvalidInput)
		}
	}
	return nil
}
