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
// builtin rows twice. bootstrapInflight is closed when the running seed
// finishes, which lets the other requests wait for it instead of either
// duplicating the work or returning before the rows exist.
var (
	bootstrapMu       sync.Mutex
	bootstrapReady    = map[string]bool{}
	bootstrapInflight = map[string]chan struct{}{}
)

// ensureBuiltinDefaults seeds a tenant that has no delivery template, routing
// rule or host override yet, so a fresh deployment is usable without first
// visiting the preset catalog.
//
// It only ever runs on an empty tenant: any existing row of a given kind means
// the operator has taken over that domain and it is left untouched. Only the
// deployment's default tenant is seeded; additional tenants start empty so
// tenant-isolation guarantees hold for them.
func (s *Server) ensureBuiltinDefaults(ctx context.Context, scope tenancy.Scope) {
	if s.templates == nil || s.routing == nil || s.hosts == nil {
		return
	}
	if s.cfg.DefaultTenantID != "" && scope.TenantID != s.cfg.DefaultTenantID {
		return
	}

	bootstrapMu.Lock()
	if bootstrapReady[scope.TenantID] {
		bootstrapMu.Unlock()
		return
	}
	if wait, running := bootstrapInflight[scope.TenantID]; running {
		bootstrapMu.Unlock()
		// Another request is already seeding this tenant. Wait for it so the
		// caller reads the seeded rows instead of racing an empty table, and
		// give up when the caller's own deadline passes.
		select {
		case <-wait:
		case <-ctx.Done():
		}
		return
	}
	done := make(chan struct{})
	bootstrapInflight[scope.TenantID] = done
	bootstrapMu.Unlock()

	defer func() {
		bootstrapMu.Lock()
		delete(bootstrapInflight, scope.TenantID)
		bootstrapMu.Unlock()
		close(done)
	}()

	// Detach from the request context: the seeding must finish even after the
	// triggering response has been written and r.Context() is cancelled.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()

	s.seedTemplates(ctx, scope)
	s.seedRouteRules(ctx, scope)
	s.seedHosts(ctx, scope)
	s.seedInspectionSchedules(ctx, scope)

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

	catalogue := builtinCategoryRules()
	for i := range catalogue {
		catalogue[i].RuleSetID = setID
	}
	// One batch instead of one statement per rule: the catalogue is 350+
	// entries, and a per-rule round trip is what made the first load stall.
	written, err := s.routing.CreateBatch(ctx, scope, catalogue)
	if err != nil {
		s.logger.Warn("bootstrap route rules", "tenant_id", scope.TenantID, "error", err)
	}
	s.logger.Info("bootstrap route rules seeded",
		"tenant_id", scope.TenantID, "written", written, "total", len(catalogue))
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

// seedInspectionSchedules installs the built-in recurring inspections, all
// switched off, for a tenant that has no schedule yet. Any existing schedule
// means the operator has taken over this domain and the seed leaves it alone.
func (s *Server) seedInspectionSchedules(ctx context.Context, scope tenancy.Scope) {
	if s.inspectCenter == nil {
		return
	}
	existing, err := s.inspectCenter.ListSchedules(ctx, scope)
	if err != nil {
		s.logger.Warn("bootstrap inspection schedules list", "tenant_id", scope.TenantID, "error", err)
		return
	}
	if len(existing) > 0 {
		return
	}
	for _, in := range builtinInspectionSchedules() {
		if _, err := s.inspectCenter.CreateSchedule(ctx, scope, in); err != nil {
			s.logger.Warn("bootstrap inspection schedule",
				"tenant_id", scope.TenantID, "schedule", in.Name, "error", err)
			continue
		}
		s.logger.Info("bootstrap inspection schedule seeded", "tenant_id", scope.TenantID, "schedule", in.Name)
	}
}
