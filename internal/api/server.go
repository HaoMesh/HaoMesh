package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/app"
	"haomesh/internal/auth"
	"haomesh/internal/catalog"
	catalogstore "haomesh/internal/catalog/storeadapter"
	"haomesh/internal/chain"
	"haomesh/internal/config"
	"haomesh/internal/credential"
	credentialstore "haomesh/internal/credential/storeadapter"
	deliverystore "haomesh/internal/delivery/storeadapter"
	"haomesh/internal/detectionplans"
	detectionplansstore "haomesh/internal/detectionplans/storeadapter"
	"haomesh/internal/gatewayadmin"
	gatewayadminstore "haomesh/internal/gatewayadmin/storeadapter"
	"haomesh/internal/host"
	hoststore "haomesh/internal/host/storeadapter"
	"haomesh/internal/ingest"
	ingeststore "haomesh/internal/ingest/storeadapter"
	"haomesh/internal/inspectioncenter"
	"haomesh/internal/metrics"
	"haomesh/internal/notify"
	"haomesh/internal/pool"
	"haomesh/internal/poolusage"
	poolusagestore "haomesh/internal/poolusage/storeadapter"
	"haomesh/internal/probes"
	probesstore "haomesh/internal/probes/storeadapter"
	"haomesh/internal/routing"
	routingstore "haomesh/internal/routing/storeadapter"
	"haomesh/internal/rules"
	rulesstore "haomesh/internal/rules/storeadapter"
	"haomesh/internal/secret"
	"haomesh/internal/share"
	"haomesh/internal/store"
	"haomesh/internal/tagging"
	taggingstore "haomesh/internal/tagging/storeadapter"
	"haomesh/internal/templates"
	templatesstore "haomesh/internal/templates/storeadapter"
	"haomesh/internal/workspace"
	workspacestore "haomesh/internal/workspace/storeadapter"
)

const version = "1.1.0"

type Server struct {
	cfg            config.Config
	store          *store.Store
	credentials    credential.Resolver
	catalog        *catalog.Service
	appSvc         *app.Service
	detectionplans *detectionplans.Service
	inspectCenter  *inspectioncenter.Service
	gatewayAdmin   *gatewayadmin.Service
	probes         *probes.Service
	poolUsage      *poolusage.Service
	ingest         *ingest.Service
	shares         *share.Service
	chains         *chain.Service
	pools          *pool.Service
	hosts          *host.Service
	routing        *routing.Service
	ruleSvc        *rules.Service
	tagging        *tagging.Service
	templates      *templates.Service
	workspace      *workspace.Service
	logger         *slog.Logger
	metrics        *metrics.Registry
	inspectionExec *inspectionExecutor
	users          *store.UserRepository
	tenants        *store.TenantRepository
	sessions       *store.SessionRepository
	apiTokens      *store.APITokenRepository
	systemSettings *store.SystemSettingsRepository
	loginLimiter   *auth.Limiter
	captchaLimiter *auth.Limiter
	captcha        *auth.CaptchaService
	notifier       *notify.Notifier
	mailer         *notify.Mailer
}

func newServer(cfg config.Config, st *store.Store, logger *slog.Logger) *Server {
	var credentials credential.Resolver
	var chainNodes chain.NodeResolver
	var chainRecords chain.RecordStore
	var poolNodes pool.NodeSource
	var poolRecords pool.RecordStore
	var shareStore share.ShareStore
	var templateStore share.TemplateSource
	var routeRules share.RouteRuleSource
	var hosts host.Resolver
	if st != nil {
		if box, err := secret.New([]byte(cfg.NodeSecretKey)); err == nil {
			st.SetSecretBox(box)
			credentials = credentialstore.New(st, box)
		} else if logger != nil {
			logger.Error("initialize store secret box", "error", err)
		}
		delivery := deliverystore.New(st)
		poolDelivery := deliverystore.NewPool(st)
		chainDelivery := deliverystore.NewChain(st)
		chainNodes = chainDelivery
		chainRecords = chainDelivery
		poolNodes = poolDelivery
		poolRecords = poolDelivery
		shareStore = deliverystore.NewShare(st)
		templateStore = delivery
		routeRules = delivery
		hosts = delivery
	}
	catalogService := catalog.NewService(catalogstore.New(st))
	detectionplansService := detectionplans.NewService(detectionplansstore.NewTargets(st))
	inspectioncenterService := newInspectionCenterService(st)
	chainService := chain.NewService(chainRecords, chainNodes, credentials, logger)
	poolService := pool.NewService([]byte(cfg.NodeSecretKey), poolRecords, poolNodes, chainService, hosts, credentials, logger)
	var hostService *host.Service
	if st != nil {
		hostService = host.NewService(hoststore.New(st))
	}
	routingDelivery := routingstore.New(st)
	routingService := routing.NewService(routingDelivery, routingDelivery)
	probesService := probes.NewService(probesstore.NewProbes(st), probesstore.NewBudget(st))
	poolUsageService := poolusage.NewService(poolusagestore.NewUsage(st), poolusagestore.NewConnections(st))
	gatewayAdminService := gatewayadmin.NewService(
		gatewayadminstore.New(st), poolService, chainService, routingService,
	)
	templateService := templates.NewService(templatesstore.New(st))
	workspaceService := workspace.NewService(workspacestore.NewSavedQuery(st))
	rulesService := rules.NewService(rulesstore.New(st))
	ingestService := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), logger)
	ingestService.SetNodeFetcher(newDetectionRunner(cfg, st, logger))
	return &Server{
		cfg:         cfg,
		store:       st,
		credentials: credentials,
		logger:      logger,
		metrics:     metrics.New(version),
		ingest:      ingestService,
		shares: share.NewService(share.Deps{
			Shares:      shareStore,
			Templates:   templateStore,
			Rules:       routeRules,
			Chains:      chainService,
			Hosts:       hosts,
			Credentials: credentials,
			Logger:      logger,
		}),
		catalog:        catalogService,
		appSvc:         app.New(st),
		detectionplans: detectionplansService,
		inspectCenter:  inspectioncenterService,
		gatewayAdmin:   gatewayAdminService,
		probes:         probesService,
		poolUsage:      poolUsageService,
		chains:         chainService,
		pools:          poolService,
		hosts:          hostService,
		routing:        routingService,
		ruleSvc:        rulesService,
		tagging:        tagging.NewService(taggingstore.New(st)),
		templates:      templateService,
		workspace:      workspaceService,
		inspectionExec: newInspectionExecutor(cfg, st, logger),
		users:          store.NewUserRepository(st),
		tenants:        store.NewTenantRepository(st),
		sessions:       store.NewSessionRepository(st),
		apiTokens:      store.NewAPITokenRepository(st),
		systemSettings: store.NewSystemSettingsRepository(st),
		mailer: notify.NewMailer(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword,
			cfg.SMTPFrom, cfg.SMTPTLSMode, cfg.SMTPInsecureSkipVerify, cfg.SMTPTimeout),
		notifier: notify.New(notify.Config{
			URLs: cfg.WebhookURLs, Secret: cfg.WebhookSecret, Timeout: cfg.WebhookTimeout, Events: cfg.WebhookEvents,
			TelegramBotToken: cfg.TelegramBotToken, TelegramChatID: cfg.TelegramChatID, TelegramAPIBase: cfg.TelegramAPIBase,
		}, logger),
		loginLimiter:   auth.NewLimiter(),
		captchaLimiter: auth.NewLimiterWith(20, auth.LimiterWindow),
		captcha:        auth.NewCaptchaService(),
	}
}

func NewServer(cfg config.Config, st *store.Store, logger *slog.Logger) *http.Server {
	s := newServer(cfg, st, logger)
	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func (s *Server) handler() http.Handler {
	apiHandler := withHTTPMetrics(s.metrics, withRequestID(withRecovery(s.logger, withLogging(s.logger,
		withAuth(s.sessions, s.apiTokens, s.cfg.AuthSessionTTL,
			withTenant(s.routes()))))))
	webDir := strings.TrimSpace(s.cfg.WebDir)
	if webDir == "" {
		return apiHandler
	}
	staticHandler := serveStaticSPA(webDir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			apiHandler.ServeHTTP(w, r)
			return
		}
		staticHandler.ServeHTTP(w, r)
	})
}

func serveStaticSPA(webDir string) http.Handler {
	root, err := filepath.Abs(webDir)
	if err != nil {
		root = webDir
	}
	root = filepath.Clean(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")

		cleanURLPath := filepath.Clean("/" + r.URL.Path)
		fullPath := filepath.Join(root, filepath.FromSlash(cleanURLPath))
		if fullPath != root && !strings.HasPrefix(fullPath, root+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
		info, statErr := os.Stat(fullPath)
		if statErr == nil && !info.IsDir() {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(w, r, fullPath)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(root, "index.html"))
	})
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("GET /api/v1/auth/captcha", s.handleAuthCaptcha)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/v1/auth/login-key", s.handleAuthLoginKey)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("POST /api/v1/auth/login-key/rotate", s.handleLoginKeyRotate)
	mux.HandleFunc("DELETE /api/v1/auth/login-key", s.handleLoginKeyDisable)
	mux.HandleFunc("GET /api/v1/api-tokens", s.handleListAPITokens)
	mux.HandleFunc("POST /api/v1/api-tokens", s.handleCreateAPIToken)
	mux.HandleFunc("POST /api/v1/api-tokens/{id}/revoke", s.handleRevokeAPIToken)
	mux.HandleFunc("DELETE /api/v1/api-tokens/{id}", s.handleDeleteAPIToken)
	mux.HandleFunc("GET /api/v1/api-tokens/{id}/secret", s.handleRevealAPIToken)
	mux.HandleFunc("PATCH /api/v1/api-tokens/{id}", s.handleUpdateAPIToken)
	mux.HandleFunc("POST /api/v1/api-tokens/{id}/rotate", s.handleRotateAPIToken)
	mux.HandleFunc("GET /api/v1/sources", s.handleListSources)
	mux.HandleFunc("POST /api/v1/sources", s.handleCreateSource)
	mux.HandleFunc("POST /api/v1/sources/fetch-favicon", s.handleFetchSourceFavicon)
	mux.HandleFunc("PATCH /api/v1/sources/{id}", s.handleUpdateSource)
	mux.HandleFunc("DELETE /api/v1/sources/{id}", s.handleDeleteSource)
	mux.HandleFunc("POST /api/v1/sources/{id}/import", s.handleImportSource)
	mux.HandleFunc("POST /api/v1/sources/{id}/refresh", s.handleRefreshSource)
	mux.HandleFunc("POST /api/v1/sources/{id}/backfill-country", s.handleBackfillSourceCountry)
	mux.HandleFunc("GET /api/v1/nodes", s.handleListNodes)
	mux.HandleFunc("GET /api/v1/members", s.handleListMembers)
	mux.HandleFunc("POST /api/v1/members", s.handleCreateMember)
	mux.HandleFunc("PATCH /api/v1/members/{id}", s.handleUpdateMember)
	mux.HandleFunc("DELETE /api/v1/members/{id}", s.handleDeleteMember)
	mux.HandleFunc("GET /api/v1/node-groups", s.handleListNodeGroups)
	mux.HandleFunc("POST /api/v1/node-groups", s.handleCreateNodeGroup)
	mux.HandleFunc("PATCH /api/v1/node-groups/{id}", s.handleUpdateNodeGroup)
	mux.HandleFunc("DELETE /api/v1/node-groups/{id}", s.handleDeleteNodeGroup)
	mux.HandleFunc("GET /api/v1/node-groups/{id}/members", s.handleListNodeGroupMembers)
	mux.HandleFunc("POST /api/v1/node-groups/{id}/members", s.handleNodeGroupMembers)
	mux.HandleFunc("GET /api/v1/nodes/stats", s.handleNodeStats)
	mux.HandleFunc("GET /api/v1/nodes/facets", s.handleNodeFacets)
	mux.HandleFunc("GET /api/v1/nodes/groups", s.handleNodeGroups)
	mux.HandleFunc("GET /api/v1/nodes/{id}", s.handleGetNode)
	mux.HandleFunc("PATCH /api/v1/nodes/{id}", s.handleUpdateNode)
	mux.HandleFunc("POST /api/v1/nodes/enabled", s.handleBulkUpdateNodes)
	mux.HandleFunc("POST /api/v1/nodes/bulk", s.handleBulkMutateNodes)
	mux.HandleFunc("POST /api/v1/nodes/{id}/tags", s.handleTagNode)
	mux.HandleFunc("GET /api/v1/nodes/{id}/inspections", s.handleListInspections)
	mux.HandleFunc("POST /api/v1/nodes/{id}/unlock-check", s.handleRunNodeUnlockCheck)
	mux.HandleFunc("GET /api/v1/nodes/{id}/inspection-runs", s.handleListInspectionRuns)
	mux.HandleFunc("GET /api/v1/events", s.handleInspectionEvents)
	mux.HandleFunc("GET /api/v1/inspection-jobs", s.handleListInspectionJobs)
	mux.HandleFunc("POST /api/v1/inspection-jobs", s.handleCreateInspectionJob)
	mux.HandleFunc("POST /api/v1/inspection-jobs/cleanup", s.handleCleanupInspectionJobs)
	mux.HandleFunc("GET /api/v1/inspection-jobs/{id}", s.handleGetInspectionJob)
	mux.HandleFunc("DELETE /api/v1/inspection-jobs/{id}", s.handleDeleteInspectionJob)
	mux.HandleFunc("POST /api/v1/inspection-jobs/{id}/cancel", s.handleCancelInspectionJob)
	mux.HandleFunc("GET /api/v1/inspection-schedules", s.handleListInspectionSchedules)
	mux.HandleFunc("POST /api/v1/inspection-schedules", s.handleCreateInspectionSchedule)
	mux.HandleFunc("PATCH /api/v1/inspection-schedules/{id}", s.handleUpdateInspectionSchedule)
	mux.HandleFunc("DELETE /api/v1/inspection-schedules/{id}", s.handleDeleteInspectionSchedule)
	mux.HandleFunc("POST /api/v1/inspection-schedules/{id}/run", s.handleRunInspectionSchedule)
	mux.HandleFunc("POST /api/v1/nodes/tags", s.handleBulkTagNodes)
	mux.HandleFunc("GET /api/v1/ingest-errors", s.handleListIngestErrors)
	mux.HandleFunc("GET /api/v1/probes/overview", s.handleProbeOverview)
	mux.HandleFunc("GET /api/v1/probes/budget", s.handleProbeBudget)
	mux.HandleFunc("GET /api/v1/probes", s.handleListProbeResults)
	mux.HandleFunc("GET /api/v1/saved-queries", s.handleListSavedQueries)
	mux.HandleFunc("POST /api/v1/shares", s.handleCreateShare)
	mux.HandleFunc("GET /api/v1/shares", s.handleListShares)
	mux.HandleFunc("PATCH /api/v1/shares/{id}", s.handleUpdateShare)
	mux.HandleFunc("DELETE /api/v1/shares/{id}", s.handleDeleteShare)
	mux.HandleFunc("POST /api/v1/shares/{id}/revoke", s.handleRevokeShare)
	mux.HandleFunc("POST /api/v1/shares/{id}/rotate-token", s.handleRotateShareToken)
	mux.HandleFunc("GET /api/v1/shares/{id}/preview", s.handlePreviewShare)
	mux.HandleFunc("GET /api/v1/shares/{id}/access-logs", s.handleListShareAccesses)
	mux.HandleFunc("GET /api/v1/shares/{id}/devices", s.handleListShareDevices)
	mux.HandleFunc("POST /api/v1/shares/{id}/devices", s.handleAddShareDevice)
	mux.HandleFunc("DELETE /api/v1/shares/{id}/devices/{hash}", s.handleDeleteShareDevice)
	mux.HandleFunc("GET /api/v1/shares/{id}/diff", s.handleShareDiff)
	mux.HandleFunc("GET /api/v1/share/{token}", s.handlePublicShare)
	mux.HandleFunc("GET /api/v1/pools", s.handleListPools)
	mux.HandleFunc("POST /api/v1/pools", s.handleCreatePool)
	mux.HandleFunc("DELETE /api/v1/pools/{id}", s.handleDeletePool)
	mux.HandleFunc("PATCH /api/v1/pools/{id}", s.handleUpdatePool)
	mux.HandleFunc("PATCH /api/v1/pools/{id}/limits", s.handleUpdatePoolLimits)
	mux.HandleFunc("GET /api/v1/pools/{id}/preview", s.handlePreviewPool)
	mux.HandleFunc("GET /api/v1/pools/{id}/credentials", s.handleGetPoolCredentials)
	mux.HandleFunc("GET /api/v1/pools/runtime/events", s.handleListPoolRuntimeEvents)
	mux.HandleFunc("GET /api/v1/pools/overview", s.handleListPoolOverview)
	mux.HandleFunc("GET /api/v1/pools/{id}/runtime", s.handleGetPoolRuntime)
	mux.HandleFunc("GET /api/v1/pools/{id}/usage", s.handleGetPoolUsage)
	mux.HandleFunc("GET /api/v1/pools/{id}/connections", s.handleListPoolConnections)
	mux.HandleFunc("POST /api/v1/pools/{id}/runtime/apply", s.handleApplyPoolRuntime)
	mux.HandleFunc("POST /api/v1/pools/{id}/runtime/rollback", s.handleRollbackPoolRuntime)
	mux.HandleFunc("POST /api/v1/pools/{id}/runtime/stop", s.handleStopPoolRuntime)
	mux.HandleFunc("GET /api/v1/chains", s.handleListChains)
	mux.HandleFunc("POST /api/v1/chains", s.handleCreateChain)
	mux.HandleFunc("PATCH /api/v1/chains/{id}", s.handleUpdateChain)
	mux.HandleFunc("DELETE /api/v1/chains/{id}", s.handleDeleteChain)
	mux.HandleFunc("GET /api/v1/chains/{id}/health", s.handleChainHealth)
	mux.HandleFunc("POST /api/v1/chains/{id}/probe", s.handleCreateChainProbe)
	mux.HandleFunc("GET /api/v1/chains/{id}/preview", s.handlePreviewChain)
	mux.HandleFunc("GET /api/v1/hosts", s.handleListHosts)
	mux.HandleFunc("POST /api/v1/hosts", s.handleCreateHost)
	mux.HandleFunc("POST /api/v1/hosts/test-doh", handleTestHostDoH)
	mux.HandleFunc("PATCH /api/v1/hosts/{id}", s.handleUpdateHost)
	mux.HandleFunc("DELETE /api/v1/hosts/{id}", s.handleDeleteHost)
	mux.HandleFunc("GET /api/v1/tags", s.handleListTags)
	mux.HandleFunc("GET /api/v1/tag-rules", s.handleListTagRules)
	mux.HandleFunc("GET /api/v1/tag-rules/suggestions", s.handleTagRuleSuggestions)
	mux.HandleFunc("POST /api/v1/tag-rules", s.handleCreateTagRule)
	mux.HandleFunc("PATCH /api/v1/tag-rules/order", s.handleReorderTagRules)
	mux.HandleFunc("PATCH /api/v1/tag-rules/{id}", s.handleUpdateTagRule)
	mux.HandleFunc("DELETE /api/v1/tag-rules/{id}", s.handleDeleteTagRule)
	mux.HandleFunc("POST /api/v1/tag-rules/apply", s.handleApplyTagRules)
	mux.HandleFunc("GET /api/v1/route-rules", s.handleListRouteRules)
	mux.HandleFunc("POST /api/v1/route-rules", s.handleCreateRouteRule)
	mux.HandleFunc("PATCH /api/v1/route-rules/order", s.handleReorderRouteRules)
	mux.HandleFunc("PATCH /api/v1/route-rules/{id}", s.handleUpdateRouteRule)
	mux.HandleFunc("POST /api/v1/route-rules/test", s.handleTestRouteRules)
	mux.HandleFunc("POST /api/v1/route-rules/apply", s.handleApplyRouteRules)
	mux.HandleFunc("GET /api/v1/routing/analytics", s.handleRoutingAnalytics)
	mux.HandleFunc("DELETE /api/v1/route-rules/{id}", s.handleDeleteRouteRule)
	mux.HandleFunc("GET /api/v1/route-rule-sets", s.handleListRouteRuleSets)
	mux.HandleFunc("POST /api/v1/route-rule-sets", s.handleCreateRouteRuleSet)
	mux.HandleFunc("PATCH /api/v1/route-rule-sets/{id}", s.handleUpdateRouteRuleSet)
	mux.HandleFunc("DELETE /api/v1/route-rule-sets/{id}", s.handleDeleteRouteRuleSet)
	// Delivery templates (multi-template CRUD + legacy default singleton + preview)
	mux.HandleFunc("GET /api/v1/delivery-templates", s.handleListDeliveryTemplates)
	mux.HandleFunc("POST /api/v1/delivery-templates", s.handleCreateDeliveryTemplate)
	mux.HandleFunc("PUT /api/v1/delivery-templates/{id}", s.handleUpdateDeliveryTemplateByID)
	mux.HandleFunc("DELETE /api/v1/delivery-templates/{id}", s.handleDeleteDeliveryTemplateByID)
	mux.HandleFunc("PUT /api/v1/delivery-template", s.handlePutDeliveryTemplate)
	mux.HandleFunc("POST /api/v1/delivery-template/preview", s.handlePreviewDeliveryTemplate)

	// Detection target endpoints (unlock, region, ip_profile, latency)
	mux.HandleFunc("GET /api/v1/detection-targets", s.handleListDetectionTargets)
	mux.HandleFunc("POST /api/v1/detection-targets", s.handleCreateDetectionTarget)
	mux.HandleFunc("PATCH /api/v1/detection-targets/{id}", s.handleUpdateDetectionTarget)
	mux.HandleFunc("DELETE /api/v1/detection-targets/{id}", s.handleDeleteDetectionTarget)
	mux.HandleFunc("POST /api/v1/detection-targets/reset", s.handleResetDetectionTargets)
	mux.HandleFunc("POST /api/v1/detection-targets/generate-route", s.handleGenerateDetectionTargetRoute)

	// Curated GitHub upstream presets & live sync across templates, routing, hosts, and detection targets
	mux.HandleFunc("GET /api/v1/upstream-presets", s.handleListUpstreamPresets)
	mux.HandleFunc("POST /api/v1/upstream-presets/sync", s.handleSyncUpstreamPresets)
	mux.HandleFunc("POST /api/v1/upstream-presets/diff", s.handleDiffUpstreamPresets)

	// System settings, account security & backup/restore
	mux.HandleFunc("GET /api/v1/system/settings", s.handleSystemSettingsGet)
	mux.HandleFunc("PUT /api/v1/system/settings", s.handleSystemSettingsUpdate)
	mux.HandleFunc("POST /api/v1/auth/account", s.handleAccountUpdate)
	mux.HandleFunc("POST /api/v1/auth/sessions/revoke-others", s.handleRevokeOtherSessions)
	mux.HandleFunc("POST /api/v1/auth/totp/setup", s.handleTOTPSetup)
	mux.HandleFunc("POST /api/v1/auth/totp/enable", s.handleTOTPEnable)
	mux.HandleFunc("POST /api/v1/auth/totp/disable", s.handleTOTPDisable)
	mux.HandleFunc("GET /api/v1/system/backup", s.handleSystemBackup)
	mux.HandleFunc("POST /api/v1/system/restore", s.handleSystemRestore)

	// MCP Streamable HTTP JSON-RPC endpoint (authenticated via API token or browser session)
	mux.HandleFunc("POST /api/v1/mcp", s.handleMCP)
	mux.HandleFunc("GET /api/v1/mcp", s.handleMCP)
	mux.HandleFunc("DELETE /api/v1/mcp", s.handleMCP)

	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "version": version})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.logger.Warn("readiness check failed", "error", err, "request_id", requestIDFrom(r.Context()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "version": version})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"code":      code,
		"message":   message,
		"requestId": requestIDFrom(r.Context()),
	})
}

type contextKey string

const requestIDKey contextKey = "request_id"

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = uuid.NewString()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func requestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Flush forwards streaming flushes. Without this, a handler wrapped by the
// logging/metrics recorders would lose http.Flusher and buffer the whole
// export in memory.
func (w *statusRecorder) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func withLogging(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logPath := r.URL.Path
		if isPublicSharePath(logPath) {
			// The token is a bearer capability; never write it to logs.
			logPath = "/api/v1/share/{token}"
		}
		logger.Info("http request",
			"method", r.Method,
			"path", logPath,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", requestIDFrom(r.Context()),
		)
	})
}

func withRecovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				// Streaming handlers use ErrAbortHandler after headers are
				// committed. Let net/http close the connection instead of
				// appending an error body to a partial response.
				if v == http.ErrAbortHandler {
					panic(v)
				}
				logger.Error("panic recovered", "panic", v, "request_id", requestIDFrom(r.Context()))
				writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
