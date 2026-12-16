package worker

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"nodehub/internal/config"
	"nodehub/internal/credential"
	"nodehub/internal/domain"
	"nodehub/internal/engine/mihomo"
	"nodehub/internal/model"
	"nodehub/internal/probe"
	"nodehub/internal/sandbox"
	"nodehub/internal/tenancy"
	"nodehub/internal/tier"
)

// ProbeRunner leases due probe schedules and records L0 entry checks plus
// optional L1 proxy HTTP checks. It is deliberately single-process for P3-2;
// the Postgres lease (SKIP LOCKED) makes adding more workers safe.
type ProbeRunner struct {
	cfg         config.Config
	ports       Store
	logger      *slog.Logger
	l0          *probe.L0
	tierCfg     tier.Config
	credentials credential.Resolver
	sandbox     *sandbox.Client
}

func NewProbeRunner(cfg config.Config, ports Store, credentials credential.Resolver, logger *slog.Logger) *ProbeRunner {
	var sandboxClient *sandbox.Client
	if cfg.ProbeSandboxURL != "" && cfg.ProbeSandboxToken != "" {
		sandboxClient = &sandbox.Client{
			URL:     cfg.ProbeSandboxURL,
			Token:   cfg.ProbeSandboxToken,
			Timeout: cfg.ProbeSandboxTimeout,
		}
	} else if cfg.ProbeSandboxURL != "" || cfg.ProbeSandboxToken != "" {
		logger.Warn("probe sandbox requires both PROBE_SANDBOX_URL and PROBE_SANDBOX_TOKEN; T3/T4 will be skipped")
	}
	return &ProbeRunner{
		cfg:         cfg,
		ports:       ports,
		logger:      logger,
		l0:          &probe.L0{Timeout: cfg.ProbeTimeout, AllowPrivate: cfg.ProbeAllowPrivate},
		tierCfg:     tier.DefaultConfig(),
		credentials: credentials,
		sandbox:     sandboxClient,
	}
}

// RunOnce executes one scheduling and probing pass. It is used by `cmd/worker
// -once` for development and smoke tests.
func (r *ProbeRunner) RunOnce(ctx context.Context) {
	r.runOnce(ctx)
}

// Run blocks until ctx is cancelled, running a probe pass every refill
// interval. A failed pass is logged and retried on the next tick.
func (r *ProbeRunner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.cfg.ProbeRefill)
	defer ticker.Stop()
	r.runOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.runOnce(ctx)
		}
	}
}

func (r *ProbeRunner) runOnce(ctx context.Context) {
	tenants, err := r.ports.ListActive(ctx)
	if err != nil {
		r.logger.Error("list probe tenants", "error", err)
		return
	}
	for _, tenant := range tenants {
		if err := ctx.Err(); err != nil {
			return
		}
		r.runTenant(ctx, tenancy.Scope{TenantID: tenant.ID})
	}
}

func (r *ProbeRunner) runTenant(ctx context.Context, scope tenancy.Scope) {
	repo := r.ports
	if _, err := repo.EnsureSchedules(ctx, scope, 5000); err != nil {
		r.logger.Error("ensure probe schedules", "tenant_id", scope.TenantID, "error", err)
		return
	}
	targets, err := repo.ClaimDue(ctx, scope, r.cfg.ProbeBatchSize, r.cfg.ProbeLease)
	if err != nil {
		r.logger.Error("claim probe schedules", "tenant_id", scope.TenantID, "error", err)
		return
	}
	if len(targets) == 0 {
		return
	}

	outcomes := make([]probeOutcome, len(targets))
	sem := make(chan struct{}, r.cfg.ProbeConcurrency)
	sourceSems := make(map[string]chan struct{})
	var sourceMu sync.Mutex
	sourceSem := func(sourceID, sourceCategory string) chan struct{} {
		sourceMu.Lock()
		defer sourceMu.Unlock()
		if sourceID == "" {
			sourceID = "__unattributed__"
		}
		s, ok := sourceSems[sourceID]
		if !ok {
			// Paid subscriptions strictly probe one node at a time to avoid
			// triggering airport anti-abuse rate limits; free/wild pools run concurrently.
			limit := r.cfg.ProbeSourceConcurrency
			if sourceCategory == model.SourceCategoryPaidSubscription {
				limit = 1
			} else if limit < 8 {
				limit = 8
			}
			s = make(chan struct{}, limit)
			sourceSems[sourceID] = s
		}
		return s
	}
	var wg sync.WaitGroup
	for i, target := range targets {
		i, target := i, target
		outcomes[i].target = target
		wg.Add(1)
		go func() {
			defer wg.Done()
			sSource := sourceSem(target.SourceID, target.SourceCategory)
			select {
			case sSource <- struct{}{}:
				defer func() { <-sSource }()
			case <-ctx.Done():
				return
			}
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			result := r.probeL0(ctx, target)
			outcomes[i].l0 = result
			r.recordProbe(ctx, scope, repo, target, result)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return
	}

	if r.cfg.ProbeL1Enabled && r.credentials != nil {
		r.probeL1Batch(ctx, scope, repo, outcomes)
	}
	if r.sandbox != nil && r.credentials != nil {
		r.probeSandboxBatch(ctx, scope, repo, outcomes)
	}
	if r.cfg.ProbeL2Enabled {
		r.probeL2L3Batch(ctx, scope, repo, outcomes)
	}

	for i := range outcomes {
		outcome := &outcomes[i]
		final := outcome.l0
		if outcome.l1 != nil {
			final = *outcome.l1
		}
		decision := r.evaluateTier(ctx, scope, repo, outcome.target)
		if decision != nil && decision.Tier == tier.Archived {
			if err := repo.DeleteSchedule(ctx, scope, outcome.target.NodeID); err != nil {
				r.logger.Error("delete archived probe schedule", "node_id", outcome.target.NodeID, "error", err)
			}
			continue
		}
		failures := outcome.target.ConsecutiveFailures
		switch {
		case final.Skipped():
			// Keep the existing streak; a skipped probe is not failure evidence.
		case final.OK:
			failures = 0
		default:
			failures++
		}
		next, state := r.nextProbe(outcome.target.Tier, final, failures)
		if decision != nil && decision.NextProbeIn > 0 &&
			(decision.Changed || decision.Tier == tier.Dead || decision.Tier == tier.Archived) {
			next = time.Now().UTC().Add(decision.NextProbeIn)
			if decision.Tier == tier.Dead || decision.Tier == tier.Archived {
				state = "backoff"
			} else {
				state = "pending"
			}
		}
		if err := repo.CompleteSchedule(ctx, scope, outcome.target.NodeID, next, state, failures); err != nil {
			r.logger.Error("complete probe schedule", "node_id", outcome.target.NodeID, "error", err)
		}
	}
}

type probeOutcome struct {
	target     model.ProbeTarget
	l0         probe.Result
	l1         *probe.Result
	l2         *probe.Result
	domainNode *domain.Node
}

func (r *ProbeRunner) probeL0(ctx context.Context, target model.ProbeTarget) probe.Result {
	start := time.Now().UTC()
	if target.TrustClass == "T3" || target.TrustClass == "T4" {
		// T3/T4 must run in the isolated outbound sandbox; the worker never
		// dials them directly. Record a skip here and let the sandbox batch
		// provide the actual observation (or leave the skip when unavailable).
		return probe.Result{
			Level:        probe.LevelL0,
			OK:           false,
			ErrorCode:    probe.ErrorCodeIsolationRequired,
			ErrorMessage: "T3/T4 probes must run in the outbound sandbox",
			ProbedAt:     start,
		}
	}
	return r.l0.Probe(ctx, probe.Target{
		NodeID:   target.NodeID,
		Protocol: target.Protocol,
		Server:   target.Server,
		Port:     target.Port,
	})
}

func (r *ProbeRunner) recordProbe(ctx context.Context, scope tenancy.Scope, repo ProbeStore, target model.ProbeTarget, result probe.Result) {
	stored := model.ProbeResult{
		NodeID:       target.NodeID,
		VantageID:    model.PlatformVantageID,
		Level:        result.Level,
		OK:           result.OK,
		LatencyMS:    result.LatencyMS,
		DurationMS:   result.DurationMS,
		ErrorCode:    result.ErrorCode,
		ErrorMessage: result.ErrorMessage,
		ProbedAt:     result.ProbedAt,
	}
	if err := repo.RecordProbeResult(ctx, scope, stored); err != nil {
		r.logger.Error("record probe result", "node_id", target.NodeID, "error", err)
		return
	}
	if result.OK {
		r.logger.Debug("probe ok", "node_id", target.NodeID, "level", result.Level, "tier", target.Tier, "latency_ms", result.DurationMS)
	} else {
		r.logger.Debug("probe not ok", "node_id", target.NodeID, "level", result.Level, "tier", target.Tier, "code", result.ErrorCode)
	}
}

// l1Eligible reports whether a node should be probed through the proxy
// session. A skipped L0 for a UDP/QUIC protocol is expected because the TCP
// handshake does not apply; L1 must still run and provide the first real
// measurement. T3/T4 isolation skips and blocked addresses stay excluded.
func l1Eligible(l0 probe.Result) bool {
	if l0.OK {
		return true
	}
	return l0.ErrorCode == probe.ErrorCodeUDPUnsupported
}

func (r *ProbeRunner) probeL1Batch(ctx context.Context, scope tenancy.Scope, repo ProbeStore, outcomes []probeOutcome) {
	eligible := make([]int, 0, len(outcomes))
	ids := make([]string, 0, len(outcomes))
	for i, outcome := range outcomes {
		if l1Eligible(outcome.l0) {
			eligible = append(eligible, i)
			ids = append(ids, outcome.target.NodeID)
		}
	}
	if len(eligible) == 0 {
		return
	}

	nodes, err := repo.ProbeNodes(ctx, scope, ids)
	if err != nil {
		r.logger.Warn("load probe nodes", "error", err)
		return
	}
	resolution, err := r.credentials.Resolve(ctx, scope, ids)
	if err != nil {
		r.logger.Warn("load node credentials", "error", err)
		return
	}
	nodesByID := make(map[string]model.ProbeNode, len(nodes))
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	engineTargets := make([]mihomo.Target, 0, len(eligible))
	order := make([]int, 0, len(eligible))
	for _, idx := range eligible {
		node, ok := nodesByID[outcomes[idx].target.NodeID]
		if !ok {
			continue
		}
		creds, ok := resolution.Credentials[node.ID]
		if !ok {
			if credErr := resolution.Errors[node.ID]; credErr != nil {
				r.logger.Warn("load probe credentials; skipping L1", "node_id", node.ID, "error", credErr)
			} else {
				r.logger.Debug("probe node has no credentials; skipping L1", "node_id", node.ID)
			}
			continue
		}
		domainNode, err := node.DomainNode()
		if err != nil {
			r.logger.Debug("build domain node; skipping L1", "node_id", node.ID, "error", err)
			continue
		}
		domainNode.Method = creds.Method
		domainNode.UUID = creds.UUID
		domainNode.Username = creds.Username
		domainNode.Password = creds.Password
		domainNode.Flow = creds.Flow
		if err := domainNode.Validate(); err != nil {
			r.logger.Debug("invalid probe config; skipping L1", "node_id", node.ID, "error", err)
			continue
		}
		outcomes[idx].domainNode = domainNode
		target := outcomes[idx].target
		var sourceLimit int64
		if target.ProbeTrafficBudget != nil {
			sourceLimit = *target.ProbeTrafficBudget
		}
		allowed, err := r.ports.Reserve(ctx, scope, target.SourceID, r.cfg.ProbeL1EstimatedBytes, sourceLimit, r.cfg.ProbeGlobalBudgetBytes)
		if err != nil {
			r.logger.Warn("reserve probe budget", "node_id", node.ID, "error", err)
			continue
		}
		if !allowed {
			r.logger.Debug("probe budget exhausted; skipping L1", "node_id", node.ID, "source_id", target.SourceID)
			continue
		}
		engineTargets = append(engineTargets, mihomo.Target{
			NodeID: node.ID,
			Name:   fmt.Sprintf("probe-%d", len(engineTargets)),
			Node:   domainNode,
		})
		order = append(order, idx)
	}
	if len(engineTargets) == 0 {
		return
	}

	results, err := mihomo.ProbeBatch(ctx, mihomo.Config{
		Binary:         r.cfg.ProbeMihomoBin,
		TestURL:        r.cfg.ProbeTestURL,
		RequestTimeout: r.cfg.ProbeTimeout,
		Concurrency:    r.cfg.ProbeConcurrency,
	}, engineTargets)
	if err != nil {
		r.logger.Warn("L1 engine batch failed", "nodes", len(engineTargets), "error", err)
		if len(results) == 0 {
			return
		}
	}
	for i, result := range results {
		if i >= len(order) {
			break
		}
		idx := order[i]
		probeResult := probe.Result{
			Level:        probe.LevelL1,
			OK:           result.OK,
			LatencyMS:    result.LatencyMS,
			DurationMS:   result.DurationMS,
			ErrorCode:    result.ErrorCode,
			ErrorMessage: result.ErrorMessage,
			ProbedAt:     time.Now().UTC(),
		}
		outcomes[idx].l1 = &probeResult
		r.recordProbe(ctx, scope, repo, outcomes[idx].target, probeResult)
	}
}

// probeSandboxBatch sends T3/T4 nodes to the outbound sandbox. It never falls
// back to dialing from the control-plane process: a sandbox failure leaves the
// existing isolation_required skip in place.
func (r *ProbeRunner) probeSandboxBatch(ctx context.Context, scope tenancy.Scope, repo ProbeStore, outcomes []probeOutcome) {
	ids := make([]string, 0)
	for _, outcome := range outcomes {
		if outcome.target.TrustClass == "T3" || outcome.target.TrustClass == "T4" {
			ids = append(ids, outcome.target.NodeID)
		}
	}
	if len(ids) == 0 {
		return
	}
	nodes, err := repo.ProbeNodes(ctx, scope, ids)
	if err != nil {
		r.logger.Warn("load sandbox nodes", "error", err)
		return
	}
	resolution, err := r.credentials.Resolve(ctx, scope, ids)
	if err != nil {
		r.logger.Warn("load sandbox node credentials", "error", err)
		return
	}
	nodesByID := make(map[string]model.ProbeNode, len(nodes))
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	targets := make([]sandbox.Target, 0, len(ids))
	order := make([]int, 0, len(ids))
	for idx := range outcomes {
		target := outcomes[idx].target
		if target.TrustClass != "T3" && target.TrustClass != "T4" {
			continue
		}
		node, ok := nodesByID[target.NodeID]
		if !ok {
			continue
		}
		creds, ok := resolution.Credentials[node.ID]
		if !ok {
			if credErr := resolution.Errors[node.ID]; credErr != nil {
				r.logger.Warn("load sandbox credentials; skipping", "node_id", node.ID, "error", credErr)
			} else {
				r.logger.Debug("sandbox node has no credentials; skipping", "node_id", node.ID)
			}
			continue
		}
		domainNode, err := node.DomainNode()
		if err != nil {
			r.logger.Debug("build sandbox node; skipping", "node_id", node.ID, "error", err)
			continue
		}
		domainNode.Method = creds.Method
		domainNode.UUID = creds.UUID
		domainNode.Username = creds.Username
		domainNode.Password = creds.Password
		domainNode.Flow = creds.Flow
		if err := domainNode.Validate(); err != nil {
			r.logger.Debug("invalid sandbox config; skipping", "node_id", node.ID, "error", err)
			continue
		}
		var sourceLimit int64
		if target.ProbeTrafficBudget != nil {
			sourceLimit = *target.ProbeTrafficBudget
		}
		allowed, err := r.ports.Reserve(ctx, scope, target.SourceID, r.cfg.ProbeL1EstimatedBytes, sourceLimit, r.cfg.ProbeGlobalBudgetBytes)
		if err != nil {
			r.logger.Warn("reserve sandbox budget", "node_id", node.ID, "error", err)
			continue
		}
		if !allowed {
			r.logger.Debug("probe budget exhausted; skipping sandbox", "node_id", node.ID)
			continue
		}
		targets = append(targets, sandbox.Target{
			NodeID: node.ID,
			Name:   fmt.Sprintf("sandbox-%d", len(targets)),
			Node:   domainNode,
		})
		order = append(order, idx)
	}
	if len(targets) == 0 {
		return
	}

	results, err := r.sandbox.Probe(ctx, targets)
	if err != nil {
		r.logger.Warn("sandbox probe batch failed", "nodes", len(targets), "error", err)
		return
	}
	for i, result := range results {
		if i >= len(order) {
			break
		}
		idx := order[i]
		code := result.ErrorCode
		if code == sandbox.ErrorCodeBlockedAddress {
			code = probe.ErrorCodeBlockedAddress
		}
		probeResult := probe.Result{
			Level:        probe.LevelL1,
			OK:           result.OK,
			LatencyMS:    result.LatencyMS,
			DurationMS:   result.DurationMS,
			ErrorCode:    code,
			ErrorMessage: result.ErrorMessage,
			ProbedAt:     time.Now().UTC(),
		}
		outcomes[idx].l1 = &probeResult
		r.recordProbe(ctx, scope, repo, outcomes[idx].target, probeResult)
	}
}

// probeL2L3Batch runs exit-info and optional speed tests after a successful
// L1. L2/L3 failures do not change the node's availability tier; they provide
// location/feature evidence for tags and routing.
func (r *ProbeRunner) probeL2L3Batch(ctx context.Context, scope tenancy.Scope, repo ProbeStore, outcomes []probeOutcome) {
	engineTargets := make([]mihomo.L2Target, 0, len(outcomes))
	order := make([]int, 0, len(outcomes))
	for idx := range outcomes {
		outcome := &outcomes[idx]
		if outcome.target.TrustClass == "T3" || outcome.target.TrustClass == "T4" {
			continue
		}
		if outcome.l1 == nil || !outcome.l1.OK || outcome.domainNode == nil {
			continue
		}
		target := outcome.target
		var sourceLimit int64
		if target.ProbeTrafficBudget != nil {
			sourceLimit = *target.ProbeTrafficBudget
		}
		allowed, err := r.ports.Reserve(ctx, scope, target.SourceID, r.cfg.ProbeL2EstimatedBytes, sourceLimit, r.cfg.ProbeGlobalBudgetBytes)
		if err != nil {
			r.logger.Warn("reserve L2 probe budget", "node_id", target.NodeID, "error", err)
			continue
		}
		if !allowed {
			r.logger.Debug("probe budget exhausted; skipping L2", "node_id", target.NodeID)
			continue
		}
		skipSpeed := !r.cfg.ProbeL3Enabled || target.NoSpeedtest
		if !skipSpeed {
			allowed, err = r.ports.Reserve(ctx, scope, target.SourceID, r.cfg.ProbeSpeedBytes, sourceLimit, r.cfg.ProbeGlobalBudgetBytes)
			if err != nil {
				r.logger.Warn("reserve L3 probe budget", "node_id", target.NodeID, "error", err)
				skipSpeed = true
			} else if !allowed {
				r.logger.Debug("probe budget exhausted; skipping L3", "node_id", target.NodeID)
				skipSpeed = true
			}
		}
		engineTargets = append(engineTargets, mihomo.L2Target{
			Target: mihomo.Target{
				NodeID: target.NodeID,
				Name:   fmt.Sprintf("meta-%d", len(engineTargets)),
				Node:   outcome.domainNode,
			},
			SkipSpeedtest: skipSpeed,
		})
		order = append(order, idx)
	}
	if len(engineTargets) == 0 {
		return
	}

	results, err := mihomo.ProbeL2L3Batch(ctx, mihomo.Config{
		Binary:        r.cfg.ProbeMihomoBin,
		ExitURL:       r.cfg.ProbeExitURL,
		SpeedURL:      r.cfg.ProbeSpeedURL,
		SpeedBytes:    r.cfg.ProbeSpeedBytes,
		MaxSpeedBytes: r.cfg.ProbeMaxSpeedBytes,
		L2Timeout:     r.cfg.ProbeL2Timeout,
		L3Timeout:     r.cfg.ProbeL3Timeout,
		L3Enabled:     r.cfg.ProbeL3Enabled,
		Concurrency:   r.cfg.ProbeConcurrency,
	}, engineTargets)
	if err != nil {
		r.logger.Warn("L2/L3 engine batch failed", "nodes", len(engineTargets), "error", err)
		if len(results) == 0 {
			return
		}
	}
	for i, result := range results {
		if i >= len(order) {
			break
		}
		idx := order[i]
		target := outcomes[idx].target
		now := time.Now().UTC()
		var asn *int
		if result.ASN > 0 {
			v := result.ASN
			asn = &v
		}
		var bytesDown *int64
		if result.BytesDown > 0 {
			v := result.BytesDown
			bytesDown = &v
		}
		l2 := probe.Result{
			Level:        probe.LevelL2,
			OK:           result.OK,
			LatencyMS:    result.LatencyMS,
			DurationMS:   result.DurationMS,
			ErrorCode:    result.ErrorCode,
			ErrorMessage: result.ErrorMessage,
			ProbedAt:     now,
		}
		if l2.OK {
			r.logger.Debug("L2 probe ok", "node_id", target.NodeID, "country", result.Country, "asn", result.ASN)
		} else {
			r.logger.Debug("L2 probe not ok", "node_id", target.NodeID, "code", result.ErrorCode)
		}
		if err := repo.RecordProbeResult(ctx, scope, model.ProbeResult{
			NodeID:       target.NodeID,
			VantageID:    model.PlatformVantageID,
			Level:        probe.LevelL2,
			OK:           result.OK,
			LatencyMS:    result.LatencyMS,
			DurationMS:   result.DurationMS,
			ErrorCode:    result.ErrorCode,
			ErrorMessage: result.ErrorMessage,
			ExitIP:       result.ExitIP,
			Country:      result.Country,
			ASN:          asn,
			IPType:       result.IPType,
			BytesDown:    bytesDown,
			ProbedAt:     now,
		}); err != nil {
			r.logger.Error("record L2 result", "node_id", target.NodeID, "error", err)
		}
		outcomes[idx].l2 = &l2
		if result.Speed == nil || result.Speed.Skipped {
			continue
		}
		speed := result.Speed
		probedAt := time.Now().UTC()
		speedResult := model.ProbeResult{
			NodeID:        target.NodeID,
			VantageID:     model.PlatformVantageID,
			Level:         probe.LevelL3,
			OK:            speed.OK,
			LatencyMS:     speed.TTFBMS,
			ThroughputBPS: speed.ThroughputBPS,
			DurationMS:    speed.DurationMS,
			ErrorCode:     speed.ErrorCode,
			ErrorMessage:  speed.ErrorMessage,
			BytesDown:     &speed.BytesDown,
			ProbedAt:      probedAt,
		}
		if err := repo.RecordProbeResult(ctx, scope, speedResult); err != nil {
			r.logger.Error("record L3 result", "node_id", target.NodeID, "error", err)
		}
	}

	probeTagged := make([]string, 0, len(outcomes))
	for _, outcome := range outcomes {
		if outcome.l2 != nil {
			probeTagged = append(probeTagged, outcome.target.NodeID)
		}
	}
	if len(probeTagged) > 0 {
		if err := r.ports.ApplyProbeTagsForNodes(ctx, scope, probeTagged); err != nil {
			r.logger.Warn("refresh probe tags", "nodes", len(probeTagged), "error", err)
		}
	}
}

// evaluateTier feeds the stored level-1 window to the tier engine. L0-only
// deployments have no level-1 samples, so the engine keeps the current tier
// until the proxy HTTP probe (P3-2) starts producing evidence.
func (r *ProbeRunner) evaluateTier(ctx context.Context, scope tenancy.Scope, repo ProbeStore, target model.ProbeTarget) *tier.Decision {
	stats, err := repo.ProbeWindowStats(ctx, scope, target.NodeID, time.Now().UTC())
	if err != nil {
		r.logger.Debug("probe window stats", "node_id", target.NodeID, "error", err)
		return nil
	}
	now := time.Now().UTC()
	lastOK := false
	if stats.LastProbeOK != nil {
		lastOK = *stats.LastProbeOK
	}
	window := tier.WindowStats{
		CurrentTier:         tier.Tier(stats.Tier),
		ProbeCount72h:       stats.ProbeCount72h,
		SuccessCount72h:     stats.SuccessCount72h,
		Availability72h:     stats.Availability72h,
		ProbeCount7d:        stats.ProbeCount7d,
		SuccessCount7d:      stats.SuccessCount7d,
		Availability7d:      stats.Availability7d,
		SampleCount:         stats.SampleCount,
		ConsecutiveFailures: stats.ConsecutiveFailures,
		FailureStreak:       stats.FailureStreak,
		LastProbeOK:         lastOK,
		TierAge:             now.Sub(stats.TierChangedAt),
		NodeAge:             stats.NodeAge,
		P95Latency:          stats.P95Latency,
	}
	if stats.ProbeCount7d > 0 {
		if err := repo.UpdateNodeScore(ctx, scope, target.NodeID, tier.Score(r.tierCfg, window), now); err != nil {
			r.logger.Debug("update node score", "node_id", target.NodeID, "error", err)
		}
	}
	decision := tier.Evaluate(r.tierCfg, now, window)
	if !decision.Changed {
		return &decision
	}
	changed, err := repo.UpdateNodeTier(ctx, scope, target.NodeID, string(decision.Tier), decision.Reason, now)
	if err != nil {
		r.logger.Error("update node tier", "node_id", target.NodeID, "error", err)
		return nil
	}
	if changed {
		r.logger.Info("tier changed",
			"node_id", target.NodeID,
			"from", stats.Tier,
			"to", decision.Tier,
			"reason", decision.Reason,
		)
	}
	return &decision
}

// nextProbe returns the next run time, schedule state and consecutive failure
// count. A skipped probe is not a failure; L0 failures get one-step backoff
// until the full tier engine consumes level-1 history.
func (r *ProbeRunner) nextProbe(currentTier string, result probe.Result, failures int) (time.Time, string) {
	interval := r.tierCfg.ProbeInterval(tier.Tier(currentTier))
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	if result.Skipped() {
		return jitter(time.Now().UTC().Add(interval)), "pending"
	}
	if !result.OK {
		exp := failures
		if exp < 1 {
			exp = 1
		}
		if exp > 7 {
			exp = 7
		}
		backoff := interval * time.Duration(1<<exp)
		if backoff > 24*time.Hour {
			backoff = 24 * time.Hour
		}
		return jitter(time.Now().UTC().Add(backoff)), "backoff"
	}
	return jitter(time.Now().UTC().Add(interval)), "pending"
}

func jitter(at time.Time) time.Time {
	factor := 0.9 + rand.Float64()*0.2
	return at.Add(time.Duration(float64(time.Until(at)) * (factor - 1)))
}
