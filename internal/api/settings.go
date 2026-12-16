package api

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"haomesh/internal/auth"
	"haomesh/internal/model"
)

type systemSettingsResponse struct {
	SiteName        string `json:"siteName"`
	SiteIcon        string `json:"siteIcon"`
	SessionTTLHours int    `json:"sessionTtlHours"`
	TOTPEnabled     bool   `json:"totpEnabled"`
	LoginKeyEnabled bool   `json:"loginKeyEnabled"`
}

type systemSettingsUpdateRequest struct {
	SiteName        string `json:"siteName"`
	SiteIcon        string `json:"siteIcon"`
	SessionTTLHours int    `json:"sessionTtlHours"`
}

func (s *Server) handleSystemSettingsGet(w http.ResponseWriter, r *http.Request) {
	settings, err := s.systemSettings.Get(r.Context())
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "settings_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, systemSettingsResponse{
		SiteName:        settings.SiteName,
		SiteIcon:        settings.SiteIcon,
		SessionTTLHours: settings.SessionTTLHours,
		TOTPEnabled:     settings.TOTPEnabled,
		LoginKeyEnabled: settings.LoginKeyEnabled,
	})
}

func validateSiteIcon(icon string) bool {
	if icon == "" {
		return true
	}
	if strings.HasPrefix(icon, "data:image/") {
		return len(icon) <= 240*1024
	}
	if strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://") {
		return len(icon) <= 2048
	}
	return len([]rune(icon)) <= 16
}

func (s *Server) handleSystemSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	var req systemSettingsUpdateRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	req.SiteName = strings.TrimSpace(req.SiteName)
	if n := len([]rune(req.SiteName)); n < 1 || n > 60 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_site_name", "siteName must be 1..60 characters")
		return
	}
	req.SiteIcon = strings.TrimSpace(req.SiteIcon)
	if !validateSiteIcon(req.SiteIcon) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_site_icon", "invalid siteIcon")
		return
	}
	if req.SessionTTLHours < 1 || req.SessionTTLHours > 8760 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_session_ttl", "sessionTtlHours must be 1..8760")
		return
	}
	updated, err := s.systemSettings.UpsertBranding(r.Context(), req.SiteName, req.SiteIcon, req.SessionTTLHours)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "settings_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, systemSettingsResponse{
		SiteName:        updated.SiteName,
		SiteIcon:        updated.SiteIcon,
		SessionTTLHours: updated.SessionTTLHours,
		TOTPEnabled:     updated.TOTPEnabled,
		LoginKeyEnabled: updated.LoginKeyEnabled,
	})
}

type accountUpdateRequest struct {
	CurrentPassword string `json:"currentPassword"`
	Email           string `json:"email"`
	DisplayName     string `json:"displayName"`
	NewPassword     string `json:"newPassword,omitempty"`
}

type accountUpdateResponse struct {
	User            authUserView `json:"user"`
	PasswordChanged bool         `json:"passwordChanged"`
}

func (s *Server) handleAccountUpdate(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req accountUpdateRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if !auth.VerifyPassword(principal.User.PasswordHash, req.CurrentPassword) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_password", "current password is incorrect")
		return
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_email", err.Error())
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = email
	}
	if len([]rune(displayName)) > 80 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_display_name", "displayName too long")
		return
	}
	ctx := r.Context()
	if err := s.users.UpdateProfile(ctx, principal.User.ID, email, displayName); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "profile_update_failed", err.Error())
		return
	}
	passwordChanged := false
	if req.NewPassword != "" {
		if err := auth.ValidatePassword(req.NewPassword, email); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_new_password", err.Error())
			return
		}
		hash, err := auth.HashPassword(req.NewPassword)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "password_hash_failed", err.Error())
			return
		}
		if err := s.users.UpdatePassword(ctx, principal.User.ID, hash); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "password_update_failed", err.Error())
			return
		}
		if err := s.sessions.RevokeUserSessions(ctx, principal.User.ID, principal.SessionID); err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "session_revoke_failed", err.Error())
			return
		}
		passwordChanged = true
	}
	user, err := s.users.ByID(ctx, principal.User.ID)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "user_reload_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, accountUpdateResponse{
		User:            userView(user),
		PasswordChanged: passwordChanged,
	})
}

func (s *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := s.sessions.RevokeUserSessions(r.Context(), principal.User.ID, principal.SessionID); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "session_revoke_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type totpSetupResponse struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauthUrl"`
}

func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "totp_secret_failed", err.Error())
		return
	}
	issuer := "HaoMesh"
	if settings, err := s.systemSettings.Get(r.Context()); err == nil && settings.SiteName != "" {
		issuer = settings.SiteName
	}
	uri := auth.FormatOTPAuthURI(issuer, principal.User.Email, secret)
	writeJSON(w, http.StatusOK, totpSetupResponse{Secret: secret, OTPAuthURL: uri})
}

type totpEnableRequest struct {
	CurrentPassword string `json:"currentPassword"`
	Secret          string `json:"secret"`
	Code            string `json:"code"`
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req totpEnableRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if !auth.VerifyPassword(principal.User.PasswordHash, req.CurrentPassword) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_password", "current password is incorrect")
		return
	}
	if strings.TrimSpace(req.Secret) == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_secret", "secret is required")
		return
	}
	if !auth.VerifyTOTP(req.Secret, req.Code) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_totp", "invalid two-factor authentication code")
		return
	}
	if err := s.systemSettings.SetTOTP(r.Context(), true, req.Secret); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "totp_enable_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type totpDisableRequest struct {
	CurrentPassword string `json:"currentPassword"`
	Code            string `json:"code"`
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req totpDisableRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if !auth.VerifyPassword(principal.User.PasswordHash, req.CurrentPassword) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_password", "current password is incorrect")
		return
	}
	settings, err := s.systemSettings.Get(r.Context())
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "totp_load_failed", err.Error())
		return
	}
	if settings.TOTPEnabled {
		if strings.TrimSpace(req.Code) == "" {
			writeAPIError(w, r, http.StatusUnauthorized, "totp_required", "two-factor authentication code is required")
			return
		}
		valid, err := s.systemSettings.VerifyTOTPCode(r.Context(), req.Code)
		if err != nil {
			writeAPIError(w, r, http.StatusInternalServerError, "totp_verify_failed", err.Error())
			return
		}
		if !valid {
			writeAPIError(w, r, http.StatusUnauthorized, "invalid_totp", "invalid two-factor authentication code")
			return
		}
	}
	if err := s.systemSettings.SetTOTP(r.Context(), false, ""); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "totp_disable_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type loginKeyPasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
}

func (s *Server) handleLoginKeyRotate(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req loginKeyPasswordRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if !auth.VerifyPassword(principal.User.PasswordHash, req.CurrentPassword) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_password", "current password is incorrect")
		return
	}
	rawBytes := make([]byte, 24)
	if _, err := rand.Read(rawBytes); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "login_key_gen_failed", err.Error())
		return
	}
	secretKey := "nh_login_" + base64.RawURLEncoding.EncodeToString(rawBytes)
	hash, err := auth.HashPassword(secretKey)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "login_key_hash_failed", err.Error())
		return
	}
	if err := s.systemSettings.SetLoginKeyHash(r.Context(), hash); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "login_key_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":             secretKey,
		"loginKeyEnabled": true,
	})
}

func (s *Server) handleLoginKeyDisable(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var req loginKeyPasswordRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if !auth.VerifyPassword(principal.User.PasswordHash, req.CurrentPassword) {
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_password", "current password is incorrect")
		return
	}
	if err := s.systemSettings.SetLoginKeyHash(r.Context(), ""); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "login_key_disable_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"loginKeyEnabled": false,
	})
}

type systemBackupSettings struct {
	SiteName        string `json:"siteName"`
	SiteIcon        string `json:"siteIcon"`
	SessionTTLHours int    `json:"sessionTtlHours"`
}

type sourceBackupItem struct {
	Name                string                  `json:"name"`
	NamePrefix          string                  `json:"namePrefix,omitempty"`
	Kind                string                  `json:"kind"`
	URL                 string                  `json:"url,omitempty"`
	TrustClass          string                  `json:"trustClass,omitempty"`
	Category            string                  `json:"category,omitempty"`
	RefreshIntervalSec  int                     `json:"refreshIntervalSec,omitempty"`
	ScheduleEnabled     bool                    `json:"scheduleEnabled"`
	UserAgent           string                  `json:"userAgent,omitempty"`
	Headers             map[string]string       `json:"headers,omitempty"`
	Note                string                  `json:"note,omitempty"`
	NameFilter          string                  `json:"nameFilter,omitempty"`
	NameExclude         string                  `json:"nameExclude,omitempty"`
	ProtocolAllow       []string                `json:"protocolAllow,omitempty"`
	ProtocolDeny        []string                `json:"protocolDeny,omitempty"`
	Logo                string                  `json:"logo,omitempty"`
	GroupName           string                  `json:"groupName,omitempty"`
	ParseUsage          bool                    `json:"parseUsage"`
	InsecureTLS         bool                    `json:"insecureTls"`
	RecheckAfterRefresh bool                    `json:"recheckAfterRefresh"`
	AutoCountry         bool                    `json:"autoCountry"`
	NameReplacements    []model.NameReplacement `json:"nameReplacements,omitempty"`
	UniqueNames         bool                    `json:"uniqueNames"`
	Enabled             bool                    `json:"enabled"`
	NoSpeedtest         bool                    `json:"noSpeedtest"`
}

type hostBackupItem struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	Resolver string `json:"resolver,omitempty"`
	Scope    string `json:"scope,omitempty"`
	Enabled  bool   `json:"enabled"`
	Note     string `json:"note,omitempty"`
}

type tagRuleBackupItem struct {
	Name      string         `json:"name"`
	Condition string         `json:"condition"`
	Add       []model.TagKey `json:"add,omitempty"`
	Remove    []model.TagKey `json:"remove,omitempty"`
	Priority  int            `json:"priority"`
	Enabled   bool           `json:"enabled"`
}

type detectionTargetBackupItem struct {
	Category     string   `json:"category"`
	Name         string   `json:"name"`
	TagSlug      string   `json:"tagSlug,omitempty"`
	MatchDomains []string `json:"matchDomains,omitempty"`
	Endpoint     string   `json:"endpoint,omitempty"`
	ExpectMarker string   `json:"expectMarker,omitempty"`
	Enabled      bool     `json:"enabled"`
	SortOrder    int      `json:"sortOrder"`
}

type routeRuleSetBackupItem struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault"`
}

type routeRuleBackupItem struct {
	Name        string           `json:"name"`
	Priority    int              `json:"priority"`
	RuleSetName string           `json:"ruleSetName,omitempty"`
	Match       model.RouteMatch `json:"match"`
	TargetType  string           `json:"targetType"`
	TargetGroup string           `json:"targetGroup,omitempty"`
	TargetTag   string           `json:"targetTag,omitempty"`
	Enabled     bool             `json:"enabled"`
}

type templateBackupItem struct {
	Name                      string                  `json:"name"`
	Preset                    string                  `json:"preset,omitempty"`
	ProxyGroupName            string                  `json:"proxyGroupName,omitempty"`
	EnableAutoGroup           bool                    `json:"enableAutoGroup"`
	AutoGroupName             string                  `json:"autoGroupName,omitempty"`
	URLTestURL                string                  `json:"urlTestUrl,omitempty"`
	URLTestIntervalSec        int                     `json:"urlTestIntervalSec,omitempty"`
	URLTestToleranceMs        int                     `json:"urlTestToleranceMs,omitempty"`
	EnableFallbackGroup       bool                    `json:"enableFallbackGroup"`
	EnableRegionGroups        bool                    `json:"enableRegionGroups"`
	AntiDNSLeak               bool                    `json:"antiDnsLeak"`
	ExcludeRegex              string                  `json:"excludeRegex,omitempty"`
	IncludeRegex              string                  `json:"includeRegex,omitempty"`
	IncludeSharedRoutingRules bool                    `json:"includeSharedRoutingRules"`
	DefaultFinalAction        string                  `json:"defaultFinalAction,omitempty"`
	DNSMode                   string                  `json:"dnsMode,omitempty"`
	DNSNameservers            []string                `json:"dnsNameservers,omitempty"`
	IsDefault                 bool                    `json:"isDefault"`
	PolicyGroups              []model.PolicyGroupSpec `json:"policyGroups,omitempty"`
	RouteRuleSetName          string                  `json:"routeRuleSetName,omitempty"`
}

type systemBackupPayload struct {
	Version          int                         `json:"version"`
	Kind             string                      `json:"kind,omitempty"`
	ExportedAt       string                      `json:"exportedAt"`
	Settings         *systemBackupSettings       `json:"settings,omitempty"`
	Sources          []sourceBackupItem          `json:"sources,omitempty"`
	Hosts            []hostBackupItem            `json:"hosts,omitempty"`
	TagRules         []tagRuleBackupItem         `json:"tagRules,omitempty"`
	DetectionTargets []detectionTargetBackupItem `json:"detectionTargets,omitempty"`
	RouteRuleSets    []routeRuleSetBackupItem    `json:"routeRuleSets,omitempty"`
	RouteRules       []routeRuleBackupItem       `json:"routeRules,omitempty"`
	Templates        []templateBackupItem        `json:"templates,omitempty"`
}

func (s *Server) handleSystemBackup(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	ctx := r.Context()
	backup := systemBackupPayload{
		Version:    1,
		Kind:       "configuration",
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
	}

	if settings, err := s.systemSettings.Get(ctx); err == nil {
		backup.Settings = &systemBackupSettings{
			SiteName:        settings.SiteName,
			SiteIcon:        settings.SiteIcon,
			SessionTTLHours: settings.SessionTTLHours,
		}
	}

	if sources, err := s.catalog.ListSources(ctx, scope); err == nil {
		for _, src := range sources {
			backup.Sources = append(backup.Sources, sourceBackupItem{
				Name:                src.Name,
				NamePrefix:          src.NamePrefix,
				Kind:                src.Kind,
				URL:                 src.URL,
				TrustClass:          src.TrustClass,
				Category:            src.Category,
				RefreshIntervalSec:  src.RefreshIntervalSec,
				ScheduleEnabled:     src.ScheduleEnabled,
				UserAgent:           src.UserAgent,
				Headers:             src.Headers,
				Note:                src.Note,
				NameFilter:          src.NameFilter,
				NameExclude:         src.NameExclude,
				ProtocolAllow:       src.ProtocolAllow,
				ProtocolDeny:        src.ProtocolDeny,
				Logo:                src.Logo,
				GroupName:           src.GroupName,
				ParseUsage:          src.ParseUsage,
				InsecureTLS:         src.InsecureTLS,
				RecheckAfterRefresh: src.RecheckAfterRefresh,
				AutoCountry:         src.AutoCountry,
				NameReplacements:    src.NameReplacements,
				UniqueNames:         src.UniqueNames,
				Enabled:             src.Enabled,
				NoSpeedtest:         src.NoSpeedtest,
			})
		}
	}

	if s.hosts != nil {
		if hosts, err := s.hosts.List(ctx, scope); err == nil {
			for _, h := range hosts {
				backup.Hosts = append(backup.Hosts, hostBackupItem{
					Hostname: h.Hostname,
					IP:       h.IP,
					Resolver: h.Resolver,
					Scope:    h.Scope,
					Enabled:  h.Enabled,
					Note:     h.Note,
				})
			}
		}
	}

	if tagRules, err := s.ruleSvc.List(ctx, scope); err == nil {
		for _, tr := range tagRules {
			backup.TagRules = append(backup.TagRules, tagRuleBackupItem{
				Name:      tr.Name,
				Condition: tr.Condition,
				Add:       tr.Add,
				Remove:    tr.Remove,
				Priority:  tr.Priority,
				Enabled:   tr.Enabled,
			})
		}
	}

	if targets, err := s.detectionplans.ListCustomTargets(ctx, scope); err == nil {
		for _, dt := range targets {
			backup.DetectionTargets = append(backup.DetectionTargets, detectionTargetBackupItem{
				Category:     dt.Category,
				Name:         dt.Name,
				TagSlug:      dt.TagSlug,
				MatchDomains: dt.MatchDomains,
				Endpoint:     dt.Endpoint,
				ExpectMarker: dt.ExpectMarker,
				Enabled:      dt.Enabled,
				SortOrder:    dt.SortOrder,
			})
		}
	}

	ruleSetNameByID := map[string]string{}
	if ruleSets, err := s.routing.ListRuleSets(ctx, scope); err == nil {
		for _, rs := range ruleSets {
			ruleSetNameByID[rs.ID] = rs.Name
			backup.RouteRuleSets = append(backup.RouteRuleSets, routeRuleSetBackupItem{
				Name:        rs.Name,
				Description: rs.Description,
				IsDefault:   rs.IsDefault,
			})
		}
	}

	if routeRules, err := s.routing.List(ctx, scope); err == nil {
		for _, rr := range routeRules {
			backup.RouteRules = append(backup.RouteRules, routeRuleBackupItem{
				Name:        rr.Name,
				Priority:    rr.Priority,
				RuleSetName: ruleSetNameByID[rr.RuleSetID],
				Match:       rr.Match,
				TargetType:  rr.TargetType,
				TargetGroup: rr.TargetGroup,
				TargetTag:   rr.TargetTag,
				Enabled:     rr.Enabled,
			})
		}
	}

	if templates, err := s.templates.List(ctx, scope); err == nil {
		for _, tmpl := range templates {
			backup.Templates = append(backup.Templates, templateBackupItem{
				Name:                      tmpl.Name,
				Preset:                    tmpl.Preset,
				ProxyGroupName:            tmpl.ProxyGroupName,
				EnableAutoGroup:           tmpl.EnableAutoGroup,
				AutoGroupName:             tmpl.AutoGroupName,
				URLTestURL:                tmpl.URLTestURL,
				URLTestIntervalSec:        tmpl.URLTestIntervalSec,
				URLTestToleranceMs:        tmpl.URLTestToleranceMs,
				EnableFallbackGroup:       tmpl.EnableFallbackGroup,
				EnableRegionGroups:        tmpl.EnableRegionGroups,
				AntiDNSLeak:               tmpl.AntiDNSLeak,
				ExcludeRegex:              tmpl.ExcludeRegex,
				IncludeRegex:              tmpl.IncludeRegex,
				IncludeSharedRoutingRules: tmpl.IncludeSharedRoutingRules,
				DefaultFinalAction:        tmpl.DefaultFinalAction,
				DNSMode:                   tmpl.DNSMode,
				DNSNameservers:            tmpl.DNSNameservers,
				IsDefault:                 tmpl.IsDefault,
				PolicyGroups:              tmpl.PolicyGroups,
				RouteRuleSetName:          ruleSetNameByID[tmpl.RouteRuleSetID],
			})
		}
	}

	if r.URL.Query().Get("download") == "1" {
		filename := "haomesh-backup-" + time.Now().UTC().Format("20060102-150405") + ".json"
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	}
	writeJSON(w, http.StatusOK, backup)
}

type systemRestoreRequest struct {
	Backup                  systemBackupPayload `json:"backup"`
	IncludeBranding         bool                `json:"includeBranding"`
	IncludeSources          bool                `json:"includeSources"`
	IncludeHosts            bool                `json:"includeHosts"`
	IncludeTagRules         bool                `json:"includeTagRules"`
	IncludeDetectionTargets bool                `json:"includeDetectionTargets"`
	IncludeRouting          bool                `json:"includeRouting"`
	IncludeTemplates        bool                `json:"includeTemplates"`
}

type restoreStats struct {
	Imported int      `json:"imported"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Errors   []string `json:"errors,omitempty"`
}

func (s *Server) handleSystemRestore(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req systemRestoreRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	if req.Backup.Version != 1 {
		writeAPIError(w, r, http.StatusBadRequest, "unsupported_backup_version", "unsupported backup version")
		return
	}
	if !req.IncludeBranding && !req.IncludeSources && !req.IncludeHosts && !req.IncludeTagRules &&
		!req.IncludeDetectionTargets && !req.IncludeRouting && !req.IncludeTemplates {
		writeAPIError(w, r, http.StatusBadRequest, "no_sections", "select at least one section to restore")
		return
	}
	ctx := r.Context()
	stats := restoreStats{}
	addFailure := func(section, item string, err error) {
		stats.Failed++
		if len(stats.Errors) >= 50 {
			return
		}
		message := strings.TrimSpace(item)
		if message != "" {
			message += ": "
		}
		message += err.Error()
		if len(message) > 500 {
			message = message[:500]
		}
		stats.Errors = append(stats.Errors, section+" — "+message)
	}

	if req.IncludeBranding && req.Backup.Settings != nil {
		if _, err := s.systemSettings.UpsertBranding(ctx, req.Backup.Settings.SiteName, req.Backup.Settings.SiteIcon, req.Backup.Settings.SessionTTLHours); err != nil {
			addFailure("branding", "", err)
		} else {
			stats.Updated++
		}
	}

	if req.IncludeSources {
		existing := map[string]struct{}{}
		if list, err := s.catalog.ListSources(ctx, scope); err == nil {
			for _, src := range list {
				existing[strings.ToLower(src.Name)] = struct{}{}
			}
		}
		for _, sb := range req.Backup.Sources {
			if _, exists := existing[strings.ToLower(sb.Name)]; exists {
				stats.Skipped++
				continue
			}
			_, err := s.catalog.CreateSource(ctx, scope, model.Source{
				Name:                sb.Name,
				NamePrefix:          sb.NamePrefix,
				Kind:                sb.Kind,
				URL:                 sb.URL,
				TrustClass:          sb.TrustClass,
				Category:            sb.Category,
				RefreshIntervalSec:  sb.RefreshIntervalSec,
				ScheduleEnabled:     sb.ScheduleEnabled,
				UserAgent:           sb.UserAgent,
				Headers:             sb.Headers,
				Note:                sb.Note,
				NameFilter:          sb.NameFilter,
				NameExclude:         sb.NameExclude,
				ProtocolAllow:       sb.ProtocolAllow,
				ProtocolDeny:        sb.ProtocolDeny,
				Logo:                sb.Logo,
				GroupName:           sb.GroupName,
				ParseUsage:          sb.ParseUsage,
				ParseUsageSet:       true,
				InsecureTLS:         sb.InsecureTLS,
				RecheckAfterRefresh: sb.RecheckAfterRefresh,
				AutoCountry:         sb.AutoCountry,
				NameReplacements:    sb.NameReplacements,
				UniqueNames:         sb.UniqueNames,
				Enabled:             sb.Enabled,
				NoSpeedtest:         sb.NoSpeedtest,
			})
			if err != nil {
				addFailure("sources", sb.Name, err)
				continue
			}
			stats.Imported++
		}
	}

	if req.IncludeHosts && s.hosts != nil {
		for _, h := range req.Backup.Hosts {
			hostScope := h.Scope
			if hostScope == "" {
				hostScope = model.HostScopeGlobal
			}
			_, created, err := s.hosts.UpsertGlobalByHostname(ctx, scope, model.CreateHostInput{
				Hostname: h.Hostname,
				IP:       h.IP,
				Resolver: h.Resolver,
				Scope:    hostScope,
				Enabled:  h.Enabled,
				Note:     h.Note,
			})
			if err != nil {
				addFailure("hosts", h.Hostname, err)
				continue
			}
			if created {
				stats.Imported++
			} else {
				stats.Updated++
			}
		}
	}

	if req.IncludeTagRules {
		for _, tr := range req.Backup.TagRules {
			prio := tr.Priority
			en := tr.Enabled
			_, created, err := s.ruleSvc.UpsertByName(ctx, scope, model.CreateTagRuleInput{
				Name:      tr.Name,
				Condition: tr.Condition,
				Add:       tr.Add,
				Remove:    tr.Remove,
				Priority:  &prio,
				Enabled:   &en,
			})
			if err != nil {
				addFailure("tag rules", tr.Name, err)
				continue
			}
			if created {
				stats.Imported++
			} else {
				stats.Updated++
			}
		}
	}

	if req.IncludeDetectionTargets {
		for _, dt := range req.Backup.DetectionTargets {
			en := dt.Enabled
			_, created, err := s.detectionplans.UpsertTargetByCategoryName(ctx, scope, model.CreateDetectionTargetInput{
				Category:     dt.Category,
				Name:         dt.Name,
				TagSlug:      dt.TagSlug,
				MatchDomains: dt.MatchDomains,
				Endpoint:     dt.Endpoint,
				ExpectMarker: dt.ExpectMarker,
				Enabled:      &en,
				SortOrder:    dt.SortOrder,
			})
			if err != nil {
				addFailure("detection targets", dt.Name, err)
				continue
			}
			if created {
				stats.Imported++
			} else {
				stats.Updated++
			}
		}
	}

	ruleSetIDByName := map[string]string{}
	if req.IncludeRouting || req.IncludeTemplates {
		if list, err := s.routing.ListRuleSets(ctx, scope); err == nil {
			for _, rs := range list {
				ruleSetIDByName[rs.Name] = rs.ID
			}
		}
	}
	if req.IncludeRouting {
		for _, rs := range req.Backup.RouteRuleSets {
			if existingID, ok := ruleSetIDByName[rs.Name]; ok && existingID != "" {
				desc := rs.Description
				isDef := rs.IsDefault
				if _, err := s.routing.UpdateRuleSet(ctx, scope, existingID, model.UpdateRouteRuleSetInput{
					Description: &desc,
					IsDefault:   &isDef,
				}); err != nil {
					addFailure("route rule sets", rs.Name, err)
				} else {
					stats.Updated++
				}
				continue
			}
			created, err := s.routing.CreateRuleSet(ctx, scope, model.CreateRouteRuleSetInput{
				Name:        rs.Name,
				Description: rs.Description,
				IsDefault:   rs.IsDefault,
			})
			if err != nil {
				addFailure("route rule sets", rs.Name, err)
				continue
			}
			ruleSetIDByName[rs.Name] = created.ID
			stats.Imported++
		}
		for _, rr := range req.Backup.RouteRules {
			prio := rr.Priority
			en := rr.Enabled
			_, created, err := s.routing.UpsertByName(ctx, scope, model.CreateRouteRuleInput{
				Name:        rr.Name,
				Priority:    &prio,
				RuleSetID:   ruleSetIDByName[rr.RuleSetName],
				Match:       rr.Match,
				TargetType:  rr.TargetType,
				TargetGroup: rr.TargetGroup,
				TargetTag:   rr.TargetTag,
				Enabled:     &en,
			})
			if err != nil {
				addFailure("route rules", rr.Name, err)
				continue
			}
			if created {
				stats.Imported++
			} else {
				stats.Updated++
			}
		}
	}

	if req.IncludeTemplates {
		for _, tmpl := range req.Backup.Templates {
			_, created, err := s.templates.UpsertByName(ctx, scope, model.UpsertDeliveryTemplateInput{
				Name:                      tmpl.Name,
				Preset:                    tmpl.Preset,
				ProxyGroupName:            tmpl.ProxyGroupName,
				EnableAutoGroup:           tmpl.EnableAutoGroup,
				AutoGroupName:             tmpl.AutoGroupName,
				URLTestURL:                tmpl.URLTestURL,
				URLTestIntervalSec:        tmpl.URLTestIntervalSec,
				URLTestToleranceMs:        tmpl.URLTestToleranceMs,
				EnableFallbackGroup:       tmpl.EnableFallbackGroup,
				EnableRegionGroups:        tmpl.EnableRegionGroups,
				AntiDNSLeak:               tmpl.AntiDNSLeak,
				ExcludeRegex:              tmpl.ExcludeRegex,
				IncludeRegex:              tmpl.IncludeRegex,
				IncludeSharedRoutingRules: tmpl.IncludeSharedRoutingRules,
				DefaultFinalAction:        tmpl.DefaultFinalAction,
				DNSMode:                   tmpl.DNSMode,
				DNSNameservers:            tmpl.DNSNameservers,
				IsDefault:                 tmpl.IsDefault,
				PolicyGroups:              tmpl.PolicyGroups,
				RouteRuleSetID:            ruleSetIDByName[tmpl.RouteRuleSetName],
			})
			if err != nil {
				addFailure("templates", tmpl.Name, err)
				continue
			}
			if created {
				stats.Imported++
			} else {
				stats.Updated++
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    stats.Failed == 0,
		"stats": stats,
	})
}
