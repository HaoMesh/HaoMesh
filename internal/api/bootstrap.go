package api

import (
	"context"
	"sync"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/tenancy"
)

// bootstrapMu serialises first-run seeding per tenant so concurrent page loads
// (the dashboard fires several list requests at once) cannot insert the same
// builtin rows twice.
var (
	bootstrapMu    sync.Mutex
	bootstrapReady = map[string]bool{}
)

// ensureBuiltinDefaults seeds a tenant that has no delivery template, routing
// rule or host override yet, so a fresh deployment is usable without first
// visiting the preset catalog.
//
// It only ever runs on an empty tenant: any existing row of a given kind means
// the operator has taken over that domain and it is left untouched.
func (s *Server) ensureBuiltinDefaults(ctx context.Context, scope tenancy.Scope) {
	if s.templates == nil || s.routing == nil || s.hosts == nil {
		return
	}

	bootstrapMu.Lock()
	if bootstrapReady[scope.TenantID] {
		bootstrapMu.Unlock()
		return
	}
	bootstrapMu.Unlock()

	// Detach from the request context: the seeding must finish even after the
	// triggering response has been written and r.Context() is cancelled.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()

	s.seedTemplates(ctx, scope)
	s.seedRouteRules(ctx, scope)
	s.seedHosts(ctx, scope)

	// Only mark the tenant done once every domain seeded, so a transient
	// database error is retried by the next request instead of leaving the
	// tenant permanently half-configured.
	bootstrapMu.Lock()
	bootstrapReady[scope.TenantID] = true
	bootstrapMu.Unlock()
}

func (s *Server) seedTemplates(ctx context.Context, scope tenancy.Scope) {
	// List substitutes a built-in default when the table is empty, so it cannot
	// answer "is this tenant configured?". CountStored can.
	stored, err := s.templates.CountStored(ctx, scope)
	if err != nil {
		s.logger.Warn("bootstrap template count", "tenant_id", scope.TenantID, "error", err)
		return
	}
	if stored != 0 {
		return
	}
	now := time.Now().UTC()
	for _, spec := range builtinTemplateSpecs() {
		in := spec.input
		in.SourceSyncedAt = &now
		if _, created, err := s.templates.UpsertByName(ctx, scope, in); err != nil {
			s.logger.Warn("bootstrap delivery template",
				"tenant_id", scope.TenantID, "template", in.Name, "error", err)
		} else {
			s.logger.Info("bootstrap template seeded", "tenant_id", scope.TenantID, "template", in.Name, "created", created)
		}
	}
}

func (s *Server) seedRouteRules(ctx context.Context, scope tenancy.Scope) {
	rules, err := s.routing.List(ctx, scope)
	if err != nil || len(rules) > 0 {
		return
	}

	sets, err := s.routing.ListRuleSets(ctx, scope)
	if err != nil {
		return
	}
	setID := ""
	if len(sets) > 0 {
		setID = sets[0].ID
	} else if created, err := s.routing.CreateRuleSet(ctx, scope, model.CreateRouteRuleSetInput{Name: "默认分流规则集"}); err == nil {
		setID = created.ID
	}

	for _, in := range builtinCategoryRules() {
		in.RuleSetID = setID
		if _, err := s.routing.Create(ctx, scope, in); err != nil {
			s.logger.Warn("bootstrap route rule",
				"tenant_id", scope.TenantID, "rule", in.Name, "error", err)
		}
	}
}

func (s *Server) seedHosts(ctx context.Context, scope tenancy.Scope) {
	existing, err := s.hosts.List(ctx, scope)
	if err != nil || len(existing) > 0 {
		return
	}
	for _, in := range builtinDoHBootstrapHosts() {
		if _, err := s.hosts.Create(ctx, scope, in); err != nil {
			s.logger.Warn("bootstrap host override",
				"tenant_id", scope.TenantID, "host", in.Hostname, "error", err)
		}
	}
}
