// Package rules evaluates tenant tag rules and materializes their effects on
// node_tags.
//
// Semantics: manual > rule > auto. Every Apply is a full rebuild inside one
// transaction: it deletes all origin='rule' node_tags for the tenant, evaluates
// enabled rules in ascending priority (ties by id), adds/removes tags, and then
// refreshes nodes.tag_keys for every affected node. Rule additions never
// overwrite a manual/auto row (INSERT ... ON CONFLICT DO NOTHING); rule
// removals only delete rule/auto rows, so manual tags always survive.
//
// Known limitation: an auto tag deleted by a rule remove is restored only when
// the next probe re-materializes probe tags. Rules do not re-run probe logic.
package rules

import (
	"context"
	"fmt"
	"sort"

	"nodehub/internal/model"
	"nodehub/internal/tenancy"
)

// Rule is the neutral tag rule DTO.
type Rule = model.TagRule

type CreateRuleInput = model.CreateTagRuleInput
type UpdateRuleInput = model.UpdateTagRuleInput
type RulePriority = model.TagRulePriority

// Transaction exposes tenant-scoped primitives for one rebuild transaction.
type Transaction interface {
	DeleteRuleOriginTags(ctx context.Context) ([]string, error)
	MatchNodes(ctx context.Context, condition string) ([]string, error)
	AddRuleTags(ctx context.Context, nodeIDs []string, add []model.TagKey) (int, error)
	RemoveRuleTags(ctx context.Context, nodeIDs []string, remove []model.TagKey) (int, error)
	RecalcTagKeys(ctx context.Context, nodeIDs []string) error
}

// Repository is the tag rule persistence port.
type Repository interface {
	Create(ctx context.Context, scope tenancy.Scope, in CreateRuleInput) (*Rule, error)
	List(ctx context.Context, scope tenancy.Scope) ([]Rule, error)
	Get(ctx context.Context, scope tenancy.Scope, id string) (*Rule, error)
	Update(ctx context.Context, scope tenancy.Scope, id string, in UpdateRuleInput) (*Rule, error)
	Reorder(ctx context.Context, scope tenancy.Scope, items []RulePriority) ([]Rule, error)
	Delete(ctx context.Context, scope tenancy.Scope, id string) error
	ListEnabled(ctx context.Context, scope tenancy.Scope) ([]Rule, error)
	WithTx(ctx context.Context, scope tenancy.Scope, fn func(Transaction) error) error
	UpsertByName(ctx context.Context, scope tenancy.Scope, in CreateRuleInput) (*Rule, bool, error)
}

// ApplyResult reports the effects of one rebuild.
//
// MatchedNodes is the number of distinct non-archived nodes matched by at least
// one enabled rule. Added/Removed count the rule-origin inserts and
// rule/auto deletions actually performed by the rules, excluding the initial
// cleanup of stale rule rows.
type ApplyResult struct {
	MatchedNodes int
	Added        int
	Removed      int
}

// Service owns tag rule evaluation through its repository port.
type Service struct {
	rules Repository
}

func NewService(rules Repository) *Service {
	return &Service{rules: rules}
}

// Create, Update, Reorder, List, Get and Delete delegate to the repository.
func (s *Service) Create(ctx context.Context, scope tenancy.Scope, in CreateRuleInput) (*Rule, error) {
	return s.rules.Create(ctx, scope, in)
}

func (s *Service) List(ctx context.Context, scope tenancy.Scope) ([]Rule, error) {
	return s.rules.List(ctx, scope)
}

func (s *Service) Update(ctx context.Context, scope tenancy.Scope, id string, in UpdateRuleInput) (*Rule, error) {
	return s.rules.Update(ctx, scope, id, in)
}

func (s *Service) Reorder(ctx context.Context, scope tenancy.Scope, items []RulePriority) ([]Rule, error) {
	return s.rules.Reorder(ctx, scope, items)
}

func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id string) error {
	return s.rules.Delete(ctx, scope, id)
}
func (s *Service) UpsertByName(ctx context.Context, scope tenancy.Scope, in CreateRuleInput) (*Rule, bool, error) {
	return s.rules.UpsertByName(ctx, scope, in)
}

// Apply rebuilds rule-origin effects from all enabled rules in the tenant.
func (s *Service) Apply(ctx context.Context, scope tenancy.Scope) (ApplyResult, error) {
	if err := scope.Validate(); err != nil {
		return ApplyResult{}, err
	}
	enabled, err := s.rules.ListEnabled(ctx, scope)
	if err != nil {
		return ApplyResult{}, err
	}
	return s.ApplyRules(ctx, scope, enabled)
}

// ApplyRules rebuilds rule-origin effects from the supplied rules. It is
// exported so tests (and a future save-and-preview path) can evaluate a
// candidate rule set without persisting it. Disabled rules are skipped; the
// slice is copied and ordered by priority then id before evaluation.
func (s *Service) ApplyRules(ctx context.Context, scope tenancy.Scope, rules []Rule) (ApplyResult, error) {
	if err := scope.Validate(); err != nil {
		return ApplyResult{}, err
	}
	ordered := OrderRules(rules)
	for _, rule := range ordered {
		if !rule.Enabled {
			continue
		}
		if err := model.ValidateRuleTagActions(rule.Add, rule.Remove); err != nil {
			return ApplyResult{}, fmt.Errorf("tag rule %q: %w", rule.Name, err)
		}
	}

	var result ApplyResult
	matched := make(map[string]struct{})
	err := s.rules.WithTx(ctx, scope, func(tx Transaction) error {
		// A stale rule tag on a node that no longer matches any rule still
		// changes tag_keys, so seed the affected set with the deleted rows.
		affected, err := tx.DeleteRuleOriginTags(ctx)
		if err != nil {
			return err
		}
		affectedSet := make(map[string]struct{}, len(affected))
		for _, id := range affected {
			affectedSet[id] = struct{}{}
		}

		for _, rule := range ordered {
			if !rule.Enabled {
				continue
			}
			nodeIDs, err := tx.MatchNodes(ctx, rule.Condition)
			if err != nil {
				return fmt.Errorf("tag rule %q: %w", rule.Name, err)
			}
			if len(nodeIDs) == 0 {
				continue
			}
			for _, id := range nodeIDs {
				matched[id] = struct{}{}
				affectedSet[id] = struct{}{}
			}
			// A rule cannot contain the same key in both actions (rejected by
			// validation above), so add-then-remove order is unambiguous.
			if len(rule.Add) > 0 {
				added, err := tx.AddRuleTags(ctx, nodeIDs, rule.Add)
				if err != nil {
					return fmt.Errorf("tag rule %q add: %w", rule.Name, err)
				}
				result.Added += added
			}
			if len(rule.Remove) > 0 {
				removed, err := tx.RemoveRuleTags(ctx, nodeIDs, rule.Remove)
				if err != nil {
					return fmt.Errorf("tag rule %q remove: %w", rule.Name, err)
				}
				result.Removed += removed
			}
		}

		affectedIDs := make([]string, 0, len(affectedSet))
		for id := range affectedSet {
			affectedIDs = append(affectedIDs, id)
		}
		sort.Strings(affectedIDs)
		if err := tx.RecalcTagKeys(ctx, affectedIDs); err != nil {
			return fmt.Errorf("refresh tag_keys: %w", err)
		}
		result.MatchedNodes = len(matched)
		return nil
	})
	if err != nil {
		return ApplyResult{}, err
	}
	return result, nil
}
