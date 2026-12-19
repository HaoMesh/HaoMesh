package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"haomesh/internal/app"
	"haomesh/internal/domain"
	"haomesh/internal/ingest"
	"haomesh/internal/model"
	"haomesh/internal/netguard"
	"haomesh/internal/notify"
	"haomesh/internal/schedule"
)

type sourceResponse struct {
	ID                  string                  `json:"id"`
	Name                string                  `json:"name"`
	NamePrefix          string                  `json:"namePrefix,omitempty"`
	Kind                string                  `json:"kind"`
	URL                 string                  `json:"url,omitempty"`
	Visibility          string                  `json:"visibility"`
	TrustClass          string                  `json:"trustClass"`
	Category            string                  `json:"category"`
	RefreshIntervalSec  int                     `json:"refreshIntervalSec"`
	RefreshCron         string                  `json:"refreshCron,omitempty"`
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
	ProxyNodeID         string                  `json:"proxyNodeId,omitempty"`
	Enabled             bool                    `json:"enabled"`
	ArchivedAt          *string                 `json:"archivedAt,omitempty"`
	LastFetchAt         string                  `json:"lastFetchAt,omitempty"`
	LastSuccessAt       string                  `json:"lastSuccessAt,omitempty"`
	LastError           string                  `json:"lastError,omitempty"`
	ConsecutiveFailures int                     `json:"consecutiveFailures"`
	QuotaBytes          *int64                  `json:"quotaBytes,omitempty"`
	UsedBytes           *int64                  `json:"usedBytes,omitempty"`
	ExpiresAt           string                  `json:"expiresAt,omitempty"`
	LatestEntryCount    int                     `json:"latestEntryCount"`
	LatestErrorCount    int                     `json:"latestErrorCount"`
	ActiveSightings     int                     `json:"activeSightings"`
	DeliveryYield       float64                 `json:"deliveryYield"`
	ProbeTrafficBudget  *int64                  `json:"probeTrafficBudgetBytes,omitempty"`
	NoSpeedtest         bool                    `json:"noSpeedtest"`
	HealthState         string                  `json:"healthState"`
	NextFetchAt         string                  `json:"nextFetchAt,omitempty"`
	FetchSuccessRate24h float64                 `json:"fetchSuccessRate24h"`
}

type createSourceRequest struct {
	Name                    string                  `json:"name"`
	NamePrefix              string                  `json:"namePrefix"`
	Kind                    string                  `json:"kind"`
	URL                     string                  `json:"url"`
	Visibility              string                  `json:"visibility"`
	TrustClass              string                  `json:"trustClass"`
	Category                string                  `json:"category"`
	RefreshIntervalSec      int                     `json:"refreshIntervalSec"`
	RefreshCron             string                  `json:"refreshCron,omitempty"`
	ScheduleEnabled         *bool                   `json:"scheduleEnabled"`
	UserAgent               string                  `json:"userAgent"`
	Headers                 map[string]string       `json:"headers"`
	Note                    string                  `json:"note"`
	NameFilter              string                  `json:"nameFilter"`
	NameExclude             string                  `json:"nameExclude"`
	ProtocolAllow           []string                `json:"protocolAllow"`
	ProtocolDeny            []string                `json:"protocolDeny"`
	Logo                    string                  `json:"logo"`
	GroupName               string                  `json:"groupName"`
	ParseUsage              *bool                   `json:"parseUsage"`
	InsecureTLS             bool                    `json:"insecureTls"`
	RecheckAfterRefresh     bool                    `json:"recheckAfterRefresh"`
	AutoCountry             bool                    `json:"autoCountry"`
	NameReplacements        []model.NameReplacement `json:"nameReplacements"`
	UniqueNames             bool                    `json:"uniqueNames"`
	ProxyNodeID             string                  `json:"proxyNodeId"`
	Enabled                 *bool                   `json:"enabled"`
	NoSpeedtest             bool                    `json:"noSpeedtest"`
	ProbeTrafficBudgetBytes *int64                  `json:"probeTrafficBudgetBytes"`
}

type updateSourceRequest struct {
	Name                    *string                  `json:"name"`
	Kind                    *string                  `json:"kind"`
	NamePrefix              *string                  `json:"namePrefix"`
	URL                     *string                  `json:"url"`
	Visibility              *string                  `json:"visibility"`
	TrustClass              *string                  `json:"trustClass"`
	Category                *string                  `json:"category"`
	RefreshIntervalSec      *int                     `json:"refreshIntervalSec"`
	RefreshCron             *string                  `json:"refreshCron"`
	ScheduleEnabled         *bool                    `json:"scheduleEnabled"`
	UserAgent               *string                  `json:"userAgent"`
	Headers                 *map[string]string       `json:"headers"`
	Note                    *string                  `json:"note"`
	NameFilter              *string                  `json:"nameFilter"`
	NameExclude             *string                  `json:"nameExclude"`
	ProtocolAllow           *[]string                `json:"protocolAllow"`
	ProtocolDeny            *[]string                `json:"protocolDeny"`
	Logo                    *string                  `json:"logo"`
	GroupName               *string                  `json:"groupName"`
	ParseUsage              *bool                    `json:"parseUsage"`
	InsecureTLS             *bool                    `json:"insecureTls"`
	RecheckAfterRefresh     *bool                    `json:"recheckAfterRefresh"`
	AutoCountry             *bool                    `json:"autoCountry"`
	NameReplacements        *[]model.NameReplacement `json:"nameReplacements"`
	UniqueNames             *bool                    `json:"uniqueNames"`
	ProxyNodeID             *string                  `json:"proxyNodeId"`
	Enabled                 *bool                    `json:"enabled"`
	NoSpeedtest             *bool                    `json:"noSpeedtest"`
	ProbeTrafficBudgetBytes *int64                   `json:"probeTrafficBudgetBytes"`
	Archived                *bool                    `json:"archived"`
}

type importRequest struct {
	Content string `json:"content"`
}

type tagNodeRequest struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

type updateNodeRequest struct {
	Enabled *bool   `json:"enabled"`
	Alias   *string `json:"alias"`
	Note    *string `json:"note"`

	// Endpoint edits. Any non-nil field recomputes identity and re-seals the
	// credential envelope. Credentials are write-only and never echoed back.
	Protocol          *string            `json:"protocol"`
	Server            *string            `json:"server"`
	Port              *int               `json:"port"`
	Transport         *domain.Transport  `json:"transport"`
	Security          *domain.Security   `json:"security"`
	Mux               *domain.Mux        `json:"mux"`
	Extra             *map[string]string `json:"extra"`
	Method            *string            `json:"method"`
	UUID              *string            `json:"uuid"`
	Username          *string            `json:"username"`
	Password          *string            `json:"password"`
	Flow              *string            `json:"flow"`
	DialerProxyNodeID *string            `json:"dialerProxyNodeId"`
}

func (r updateNodeRequest) hasEndpointChanges() bool {
	return r.Protocol != nil || r.Server != nil || r.Port != nil ||
		r.Transport != nil || r.Security != nil || r.Mux != nil || r.Extra != nil ||
		r.Method != nil || r.UUID != nil || r.Username != nil || r.Password != nil || r.Flow != nil ||
		r.DialerProxyNodeID != nil
}

type bulkUpdateNodeRequest struct {
	NodeIDs []string `json:"nodeIds"`
	Enabled *bool    `json:"enabled"`
}

type bulkMutateNodeRequest struct {
	NodeIDs           []string `json:"nodeIds"`
	Delete            bool     `json:"delete"`
	GroupID           string   `json:"groupId"`
	Visibility        *string  `json:"visibility"`
	TrustClass        *string  `json:"trustClass"`
	Country           *string  `json:"country"`
	DialerProxyNodeID *string  `json:"dialerProxyNodeId"`
	SourceID          string   `json:"sourceId"`
	TagsAdd           []string `json:"tagsAdd"`
	TagsRemove        []string `json:"tagsRemove"`
}

type nodeResponse struct {
	ID                     string               `json:"id"`
	Protocol               string               `json:"protocol"`
	Server                 string               `json:"server"`
	Port                   int                  `json:"port"`
	DisplayName            string               `json:"displayName"`
	Alias                  *string              `json:"alias,omitempty"`
	Note                   *string              `json:"note,omitempty"`
	SourceName             string               `json:"sourceName,omitempty"`
	Visibility             string               `json:"visibility"`
	TrustClass             string               `json:"trustClass"`
	Tier                   string               `json:"tier"`
	SourceCategory         string               `json:"sourceCategory"`
	Score                  float64              `json:"score"`
	Enabled                bool                 `json:"enabled"`
	LastSeenAt             string               `json:"lastSeenAt"`
	LastProbeOK            *bool                `json:"lastProbeOk,omitempty"`
	LastProbeAt            string               `json:"lastProbeAt,omitempty"`
	LastCheckedAt          string               `json:"lastCheckedAt,omitempty"`
	Tags                   []string             `json:"tags"`
	Transport              domain.Transport     `json:"transport"`
	Security               domain.Security      `json:"security"`
	Mux                    domain.Mux           `json:"mux"`
	DialerProxyNodeID      string               `json:"dialerProxyNodeId,omitempty"`
	TagDetails             []tagDetailResponse  `json:"tagDetails"`
	Sources                []nodeSourceResponse `json:"sources"`
	PrimarySource          *nodeSourceSummary   `json:"primarySource"`
	LatencyMS              *int                 `json:"latencyMs,omitempty"`
	ThroughputBPS          *int64               `json:"throughputBps,omitempty"`
	Country                string               `json:"country,omitempty"`
	ExitIP                 string               `json:"exitIp,omitempty"`
	IPType                 string               `json:"ipType,omitempty"`
	ASN                    *int                 `json:"asn,omitempty"`
	City                   string               `json:"city,omitempty"`
	Region                 string               `json:"region,omitempty"`
	ProbeLevel             *int                 `json:"probeLevel,omitempty"`
	ConsecutiveFailures    *int                 `json:"consecutiveFailures,omitempty"`
	NextProbeAt            string               `json:"nextProbeAt,omitempty"`
	LastSuccessAt          string               `json:"lastSuccessAt,omitempty"`
	UnlockStatus           string               `json:"unlockStatus,omitempty"`
	InspectionUnlockStatus string               `json:"inspectionUnlockStatus,omitempty"`
	InspectionGranted      *int                 `json:"inspectionGranted,omitempty"`
	InspectionTotal        *int                 `json:"inspectionTotal,omitempty"`
	LastInspectionID       string               `json:"lastInspectionId,omitempty"`
	LastInspectionAt       string               `json:"lastInspectionAt,omitempty"`
	LastInspectionStatus   string               `json:"lastInspectionStatus,omitempty"`
}

type tagDetailResponse struct {
	Key        string   `json:"key"`
	Origin     string   `json:"origin"`
	Confidence *float64 `json:"confidence"`
}

type nodeSourceResponse struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Category   string  `json:"category"`
	ExpiresAt  *string `json:"expiresAt"`
	Active     bool    `json:"active"`
	LastSeenAt string  `json:"lastSeenAt"`
}

// nodeSourceSummary is the primary-source projection used by the list column.
type nodeSourceSummary struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Category  string  `json:"category"`
	ExpiresAt *string `json:"expiresAt"`
}

type ingestErrorResponse struct {
	ID           int64  `json:"id"`
	SourceID     string `json:"sourceId"`
	RawEntry     string `json:"rawEntry"`
	ErrorCode    string `json:"errorCode"`
	ErrorMessage string `json:"errorMessage"`
	OccurredAt   string `json:"occurredAt"`
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sources, err := s.catalog.ListSources(r.Context(), scope)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]sourceResponse, 0, len(sources))
	for _, source := range sources {
		out = append(out, toSourceResponse(source))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": out})
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req createSourceRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Name == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "name is required")
		return
	}
	if req.Kind == "" {
		req.Kind = "manual"
	}
	if !validKind(req.Kind) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_kind", "kind must be subscription_url, file, api or manual")
		return
	}
	if req.Visibility == "" {
		req.Visibility = "private"
	}
	if req.Visibility != "private" && req.Visibility != "public" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_visibility", "visibility must be private or public")
		return
	}
	if req.TrustClass == "" {
		req.TrustClass = "T4"
	}
	if !validTrustClass(req.TrustClass) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_trust", "trustClass must be T0..T4")
		return
	}
	if req.Category == "" {
		req.Category = model.SourceCategoryUnclassified
	}
	if !model.ValidSourceCategory(req.Category) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_category", "category must be paid_subscription, public_free, wild, transparent or unclassified")
		return
	}
	if req.Kind == "subscription_url" && req.URL == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_url", "url is required for subscription_url sources")
		return
	}
	if req.ProbeTrafficBudgetBytes != nil && *req.ProbeTrafficBudgetBytes < 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_probe_budget", "probeTrafficBudgetBytes must be non-negative")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	scheduleEnabled := true
	if req.ScheduleEnabled != nil {
		scheduleEnabled = *req.ScheduleEnabled
	}
	headers, nameFilter, allow, deny, err := validateSourceManagement(req.Headers, req.NameFilter, req.ProtocolAllow, req.ProtocolDeny)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
		return
	}
	nameExclude, err := validateSourceRegex("name exclude", req.NameExclude)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
		return
	}
	logo, groupName, replacements, err := validateSourceBranding(req.Logo, req.GroupName, req.NameReplacements)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
		return
	}
	parseUsage := true
	if req.ParseUsage != nil {
		parseUsage = *req.ParseUsage
	}
	proxyNodeID := strings.TrimSpace(req.ProxyNodeID)
	if proxyNodeID != "" {
		if _, err := s.catalog.GetNode(r.Context(), scope, proxyNodeID); err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_proxy_node", "proxy node not found in this tenant")
			return
		}
	}
	source, err := s.catalog.CreateSource(r.Context(), scope, model.Source{
		Name:                    req.Name,
		NamePrefix:              strings.TrimSpace(req.NamePrefix),
		Kind:                    req.Kind,
		URL:                     req.URL,
		Visibility:              req.Visibility,
		TrustClass:              req.TrustClass,
		Category:                req.Category,
		RefreshIntervalSec:      req.RefreshIntervalSec,
		RefreshCron:             req.RefreshCron,
		ScheduleEnabled:         scheduleEnabled,
		UserAgent:               req.UserAgent,
		Headers:                 headers,
		Note:                    strings.TrimSpace(req.Note),
		NameFilter:              nameFilter,
		NameExclude:             nameExclude,
		ProtocolAllow:           allow,
		ProtocolDeny:            deny,
		Logo:                    logo,
		GroupName:               groupName,
		ParseUsage:              parseUsage,
		ParseUsageSet:           true,
		InsecureTLS:             req.InsecureTLS,
		RecheckAfterRefresh:     req.RecheckAfterRefresh,
		AutoCountry:             req.AutoCountry,
		NameReplacements:        replacements,
		UniqueNames:             req.UniqueNames,
		ProxyNodeID:             proxyNodeID,
		Enabled:                 enabled,
		NoSpeedtest:             req.NoSpeedtest,
		ProbeTrafficBudgetBytes: req.ProbeTrafficBudgetBytes,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toSourceResponse(*source))
}

func (s *Server) handleUpdateSource(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateSourceRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	current, err := s.catalog.GetSource(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	if req.Kind != nil {
		kind := strings.TrimSpace(*req.Kind)
		if !validKind(kind) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_kind", "kind must be subscription_url, file, api or manual")
			return
		}
		if kind == "subscription_url" {
			url := current.URL
			if req.URL != nil {
				url = strings.TrimSpace(*req.URL)
			}
			if url == "" {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_url", "url is required when switching to subscription_url")
				return
			}
		}
		req.Kind = &kind
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_name", "name is required")
			return
		}
		req.Name = &name
	}
	if req.Visibility != nil && *req.Visibility != "private" && *req.Visibility != "public" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_visibility", "visibility must be private or public")
		return
	}
	if req.TrustClass != nil && !validTrustClass(*req.TrustClass) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_trust", "trustClass must be T0..T4")
		return
	}
	if req.Category != nil && !model.ValidSourceCategory(*req.Category) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_category", "category must be paid_subscription, public_free, wild, transparent or unclassified")
		return
	}
	if req.RefreshCron != nil && strings.TrimSpace(*req.RefreshCron) != "" && !schedule.Valid(*req.RefreshCron) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_refresh_cron", "refreshCron must be a valid 5-field cron expression")
		return
	}
	if req.RefreshIntervalSec != nil && (*req.RefreshIntervalSec < 60 || *req.RefreshIntervalSec > 30*24*3600) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_refresh_interval", "refreshIntervalSec must be between 60 and 2592000")
		return
	}
	if req.URL != nil && current.Kind == "subscription_url" && strings.TrimSpace(*req.URL) == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_url", "url is required for subscription_url sources")
		return
	}
	if req.ProbeTrafficBudgetBytes != nil && *req.ProbeTrafficBudgetBytes < 0 {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_probe_budget", "probeTrafficBudgetBytes must be non-negative")
		return
	}
	if req.Headers != nil || req.NameFilter != nil || req.ProtocolAllow != nil || req.ProtocolDeny != nil {
		headers := current.Headers
		if req.Headers != nil {
			headers = *req.Headers
		}
		nameFilter := current.NameFilter
		if req.NameFilter != nil {
			nameFilter = *req.NameFilter
		}
		allow, deny := current.ProtocolAllow, current.ProtocolDeny
		if req.ProtocolAllow != nil {
			allow = *req.ProtocolAllow
		}
		if req.ProtocolDeny != nil {
			deny = *req.ProtocolDeny
		}
		validHeaders, validFilter, validAllow, validDeny, err := validateSourceManagement(headers, nameFilter, allow, deny)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
			return
		}
		if req.Headers != nil {
			req.Headers = &validHeaders
		}
		if req.NameFilter != nil {
			req.NameFilter = &validFilter
		}
		if req.ProtocolAllow != nil {
			req.ProtocolAllow = &validAllow
		}
		if req.ProtocolDeny != nil {
			req.ProtocolDeny = &validDeny
		}
	}
	if req.NameExclude != nil {
		validExclude, err := validateSourceRegex("name exclude", *req.NameExclude)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
			return
		}
		req.NameExclude = &validExclude
	}
	if req.ProxyNodeID != nil {
		value := strings.TrimSpace(*req.ProxyNodeID)
		if value != "" {
			if _, err := s.catalog.GetNode(r.Context(), scope, value); err != nil {
				writeAPIError(w, r, http.StatusBadRequest, "invalid_proxy_node", "proxy node not found in this tenant")
				return
			}
		}
		req.ProxyNodeID = &value
	}
	if req.Logo != nil || req.GroupName != nil || req.NameReplacements != nil {
		logo := current.Logo
		if req.Logo != nil {
			logo = *req.Logo
		}
		group := current.GroupName
		if req.GroupName != nil {
			group = *req.GroupName
		}
		replacements := current.NameReplacements
		if req.NameReplacements != nil {
			replacements = *req.NameReplacements
		}
		validLogo, validGroup, validReplacements, err := validateSourceBranding(logo, group, replacements)
		if err != nil {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_source_options", err.Error())
			return
		}
		if req.Logo != nil {
			req.Logo = &validLogo
		}
		if req.GroupName != nil {
			req.GroupName = &validGroup
		}
		if req.NameReplacements != nil {
			req.NameReplacements = &validReplacements
		}
	}
	updated, err := s.catalog.UpdateSource(r.Context(), scope, current.ID, model.SourceUpdate{
		Name:                    req.Name,
		NamePrefix:              req.NamePrefix,
		URL:                     req.URL,
		Visibility:              req.Visibility,
		TrustClass:              req.TrustClass,
		Category:                req.Category,
		RefreshIntervalSec:      req.RefreshIntervalSec,
		RefreshCron:             req.RefreshCron,
		ScheduleEnabled:         req.ScheduleEnabled,
		UserAgent:               req.UserAgent,
		Headers:                 req.Headers,
		Note:                    trimmedPtr(req.Note),
		NameFilter:              req.NameFilter,
		NameExclude:             req.NameExclude,
		ProtocolAllow:           req.ProtocolAllow,
		ProtocolDeny:            req.ProtocolDeny,
		Logo:                    req.Logo,
		GroupName:               trimmedPtr(req.GroupName),
		ParseUsage:              req.ParseUsage,
		InsecureTLS:             req.InsecureTLS,
		RecheckAfterRefresh:     req.RecheckAfterRefresh,
		AutoCountry:             req.AutoCountry,
		NameReplacements:        req.NameReplacements,
		UniqueNames:             req.UniqueNames,
		ProxyNodeID:             req.ProxyNodeID,
		Kind:                    req.Kind,
		Enabled:                 req.Enabled,
		NoSpeedtest:             req.NoSpeedtest,
		ProbeTrafficBudgetBytes: req.ProbeTrafficBudgetBytes,
		Archived:                req.Archived,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSourceResponse(*updated))
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	orphansRemoved, err := s.catalog.DeleteSource(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":            true,
		"orphanNodesRemoved": orphansRemoved,
	})
}

func (s *Server) handleImportSource(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	sourceID := r.PathValue("id")
	source, err := s.catalog.GetSource(r.Context(), scope, sourceID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	if source.Kind == "subscription_url" {
		writeAPIError(w, r, http.StatusConflict, "subscription_import_disabled",
			"subscription URL sources are refreshed from their URL and do not accept manual imports")
		return
	}
	var req importRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	result, err := s.ingest.ImportContent(r.Context(), scope, sourceID, req.Content)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleBackfillSourceCountry fills empty measured countries for one source
// from its nodes' latest active sighting names. Measured values are never
// overwritten.
func (s *Server) handleBackfillSourceCountry(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	updated, err := s.ingest.BackfillCountries(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated": updated})
}

func (s *Server) handleRefreshSource(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	result, err := s.ingest.RefreshSource(r.Context(), scope, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "source not found")
			return
		}
		if errors.Is(err, ingest.ErrSourceDisabled) {
			writeAPIError(w, r, http.StatusConflict, "source_disabled", "source is disabled")
			return
		}
		var cooldown *ingest.RefreshCooldownError
		if errors.As(err, &cooldown) {
			seconds := int(math.Ceil(cooldown.RetryAfter.Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeAPIError(w, r, http.StatusTooManyRequests, "refresh_cooldown", err.Error())
			return
		}
		s.logger.Warn("refresh source", "source_id", r.PathValue("id"), "error", err, "request_id", requestIDFrom(r.Context()))
		writeAPIError(w, r, http.StatusBadGateway, "fetch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleTagNode(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req tagNodeRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	add, err := parseTagKeys(req.Add)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	remove, err := parseTagKeys(req.Remove)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	if err := s.catalog.ApplyManualTags(r.Context(), scope, r.PathValue("id"), add, remove); err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "node not found")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func parseTagKeys(values []string) ([]model.TagKey, error) {
	out := make([]model.TagKey, 0, len(values))
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		namespace, value, ok := strings.Cut(raw, ":")
		if !ok || strings.TrimSpace(namespace) == "" || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("tag %q must be namespace:value", raw)
		}
		out = append(out, model.TagKey{Namespace: strings.TrimSpace(namespace), Value: strings.TrimSpace(value)})
	}
	return out, nil
}

func parseNodeSortParams(values url.Values) (model.NodeSortKey, model.NodeSortDir, model.NodeSortKey, model.NodeSortDir, string, error) {
	sortKey, err := model.ParseNodeSort(values.Get("sort"))
	if err != nil {
		return "", "", "", "", "invalid_sort", err
	}
	dir, err := model.ParseNodeSortDir(values.Get("dir"))
	if err != nil {
		return "", "", "", "", "invalid_dir", err
	}
	var sort2Key model.NodeSortKey
	if raw2 := values.Get("sort2"); raw2 != "" {
		sort2Key, err = model.ParseNodeSort(raw2)
		if err != nil {
			return "", "", "", "", "invalid_sort", err
		}
	}
	var dir2 model.NodeSortDir
	if rawDir2 := values.Get("dir2"); rawDir2 != "" {
		dir2, err = model.ParseNodeSortDir(rawDir2)
		if err != nil {
			return "", "", "", "", "invalid_dir", err
		}
	} else if sort2Key != "" {
		dir2 = model.NodeSortDesc
	}
	return sortKey, dir, sort2Key, dir2, "", nil
}

// parseNodeGroupParams reads the optional groupBy/group pair. Both parameters
// must be present together. An explicitly empty group is preserved: it is the
// unknown-country bucket and only valid when groupBy=country.
func parseNodeGroupParams(values url.Values) (model.NodeGroupKey, string, error) {
	groupByValues, hasGroupBy := values["groupBy"]
	groupValues, hasGroup := values["group"]
	if !hasGroupBy && !hasGroup {
		return "", "", nil
	}
	if hasGroupBy && !hasGroup {
		return "", "", fmt.Errorf("%w: group is required when groupBy is set", model.ErrInvalidGroup)
	}
	if !hasGroupBy {
		return "", "", fmt.Errorf("%w: groupBy is required when group is set", model.ErrInvalidGroupBy)
	}
	groupBy, err := model.ParseNodeGroupKey(groupByValues[0])
	if err != nil {
		return "", "", err
	}
	if err := model.ValidateNodeGroup(groupBy, groupValues[0]); err != nil {
		return "", "", err
	}
	return groupBy, groupValues[0], nil
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed < 1 || parsed > 500 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = parsed
	}
	sortKey, dir, sort2Key, dir2, sortErrCode, err := parseNodeSortParams(r.URL.Query())
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, sortErrCode, err.Error())
		return
	}
	groupBy, group, err := parseNodeGroupParams(r.URL.Query())
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	withTotal := false
	switch total := r.URL.Query().Get("total"); total {
	case "", "0":
	case "1":
		withTotal = true
	default:
		writeAPIError(w, r, http.StatusBadRequest, "invalid_total", "total must be empty, 0 or 1")
		return
	}
	result, err := s.catalog.SearchNodes(r.Context(), scope, model.NodeSearchInput{
		Query:     r.URL.Query().Get("q"),
		Limit:     limit,
		Cursor:    r.URL.Query().Get("cursor"),
		Sort:      sortKey,
		Dir:       dir,
		Sort2:     sort2Key,
		Dir2:      dir2,
		WithTotal: withTotal,
		GroupBy:   groupBy,
		Group:     group,
	})
	if err != nil {
		if errors.Is(err, model.ErrInvalidCursor) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_cursor", err.Error())
			return
		}
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]nodeResponse, 0, len(result.Nodes))
	for _, node := range result.Nodes {
		out = append(out, toNodeResponse(node))
	}
	body := map[string]any{"nodes": out, "nextCursor": result.NextCursor}
	if result.Total != nil {
		body["total"] = *result.Total
	}
	writeJSON(w, http.StatusOK, body)
}

// handleNodeStats returns the tenant-scoped node health counters used by the
// overview cards. It accepts the same q expression as the node list, so a
// filtered card row always agrees with the filtered list.
func (s *Server) handleNodeStats(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	stats, err := s.catalog.NodeStats(r.Context(), scope, r.URL.Query().Get("q"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{
		"total":        stats.Total,
		"enabled":      stats.Enabled,
		"healthy":      stats.Healthy,
		"unavailable":  stats.Unavailable,
		"pending":      stats.Pending,
		"noConclusion": stats.NoConclusion,
		"private":      stats.Private,
		"public":       stats.Public,
	})
}

// handleNodeFacets returns value counts per dimension over the same q-filtered
// tenant set as the list. Each dimension is independent and totals to the
// same count as /nodes/stats?q=.
func (s *Server) handleNodeFacets(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	facets, err := s.catalog.NodeFacets(r.Context(), scope, r.URL.Query().Get("q"))
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, facets)
}

// handleNodeGroups returns per-value counts for one grouping dimension over the
// same q-filtered tenant set as the list. Groups use the same flag:blocked
// exclusion as the list, so their total equals the q-filtered list count.
func (s *Server) handleNodeGroups(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	groupBy, err := model.ParseNodeGroupKey(r.URL.Query().Get("groupBy"))
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_group_by", err.Error())
		return
	}
	groups, err := s.catalog.NodeGroups(r.Context(), scope, r.URL.Query().Get("q"), groupBy)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, err := uuid.Parse(id); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "node id must be a UUID")
		return
	}
	node, err := s.catalog.GetNode(r.Context(), scope, id)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toNodeResponse(*node))
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req updateNodeRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Enabled == nil && req.Alias == nil && req.Note == nil && !req.hasEndpointChanges() {
		writeAPIError(w, r, http.StatusBadRequest, "empty_update", "at least one node field is required")
		return
	}
	if err := validateNodeMetadata("alias", req.Alias); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_alias", err.Error())
		return
	}
	if err := validateNodeMetadata("note", req.Note); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_note", err.Error())
		return
	}
	node, err := s.catalog.UpdateNode(r.Context(), scope, r.PathValue("id"), model.UpdateNodeInput{
		Enabled:           req.Enabled,
		Alias:             req.Alias,
		Note:              req.Note,
		Protocol:          req.Protocol,
		Server:            req.Server,
		Port:              req.Port,
		Transport:         req.Transport,
		Security:          req.Security,
		Mux:               req.Mux,
		Extra:             req.Extra,
		Method:            req.Method,
		UUID:              req.UUID,
		Username:          req.Username,
		Password:          req.Password,
		Flow:              req.Flow,
		DialerProxyNodeID: req.DialerProxyNodeID,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toNodeResponse(*node))
}

// validateNodeMetadata enforces the D-048 field contract before the database
// CHECK constraints see the value. Length is measured in characters (runes),
// matching PostgreSQL char_length; all Unicode control characters are
// rejected. An empty string is valid and means "clear to NULL"; the store
// performs that conversion.
func validateNodeMetadata(field string, value *string) error {
	if value == nil {
		return nil
	}
	if utf8.RuneCountInString(*value) > 128 {
		return fmt.Errorf("%s must be at most 128 characters", field)
	}
	for _, r := range *value {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s must not contain control characters", field)
		}
	}
	return nil
}

func (s *Server) handleBulkMutateNodes(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req bulkMutateNodeRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Delete && (len(req.TagsAdd) > 0 || len(req.TagsRemove) > 0) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_bulk_operation", "tags cannot be combined with delete")
		return
	}
	addTags, err := parseTagKeys(req.TagsAdd)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	removeTags, err := parseTagKeys(req.TagsRemove)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
		return
	}
	for _, tag := range append(append([]model.TagKey{}, addTags...), removeTags...) {
		if model.IsReservedTagNamespace(tag.Namespace) {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", model.ReservedTagNamespaceError(tag.Namespace, "set manually").Error())
			return
		}
	}
	count, err := s.appSvc.BulkMutateNodes(r.Context(), scope, app.BulkNodeMutateInput{
		NodeIDs: req.NodeIDs, Delete: req.Delete, GroupID: req.GroupID,
		Visibility: req.Visibility, TrustClass: req.TrustClass, Country: req.Country, DialerProxyNodeID: req.DialerProxyNodeID,
		SourceID: req.SourceID,
	})
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more nodes or the group were not found in this tenant")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_bulk_operation", err.Error())
		return
	}
	if len(addTags) > 0 || len(removeTags) > 0 {
		if err := s.catalog.ApplyManualTagsBulk(r.Context(), scope, req.NodeIDs, addTags, removeTags); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more nodes were not found in this tenant")
				return
			}
			writeAPIError(w, r, http.StatusBadRequest, "invalid_tag", err.Error())
			return
		}
	}
	if req.Delete && s.notifier != nil {
		s.notifier.Publish(r.Context(), notify.EventNodeBulkDeleted, "", fmt.Sprintf("%d nodes deleted via bulk operation", count))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nodes": count})
}

func (s *Server) handleBulkUpdateNodes(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	var req bulkUpdateNodeRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Enabled == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_enabled", "enabled is required")
		return
	}
	// D-037 requires the whole batch to be atomic and caps it at 1000 ids.
	// Chunking here would split one atomic operation into several commits, so
	// the API keeps the cap and returns an actionable error instead.
	if len(req.NodeIDs) > 1000 {
		writeAPIError(w, r, http.StatusBadRequest, "too_many_nodes",
			"nodeIds is limited to 1000 per request; split the selection into batches of at most 1000")
		return
	}
	count, err := s.catalog.SetNodeEnabledBulk(r.Context(), scope, req.NodeIDs, *req.Enabled)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			writeAPIError(w, r, http.StatusNotFound, "not_found", "one or more nodes were not found in this tenant")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_node_ids", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "nodes": count})
}

func toNodeResponse(node model.Node) nodeResponse {
	nr := nodeResponse{
		ID:                   node.ID,
		Protocol:             node.Protocol,
		Server:               node.Server,
		Port:                 node.Port,
		DisplayName:          node.DisplayName,
		Alias:                node.Alias,
		Note:                 node.Note,
		SourceName:           node.SourceName,
		Visibility:           node.Visibility,
		TrustClass:           node.TrustClass,
		Tier:                 node.Tier,
		SourceCategory:       node.SourceCategory,
		Score:                node.Score,
		Enabled:              node.Enabled,
		LastSeenAt:           node.LastSeenAt.UTC().Format(time.RFC3339),
		Tags:                 node.Tags,
		Transport:            node.Transport,
		Security:             node.Security,
		Mux:                  node.Mux,
		DialerProxyNodeID:    node.DialerProxyNodeID,
		TagDetails:           make([]tagDetailResponse, 0, len(node.TagDetails)),
		Sources:              make([]nodeSourceResponse, 0, len(node.Sources)),
		LatencyMS:            node.LastLatencyMS,
		ThroughputBPS:        node.LastThroughputBPS,
		Country:              node.LastCountry,
		ExitIP:               node.LastExitIP,
		IPType:               node.IPType,
		ASN:                  node.ASN,
		City:                 node.City,
		Region:               node.Region,
		ProbeLevel:           node.LastProbeLevel,
		ConsecutiveFailures:  node.ConsecutiveFailures,
		UnlockStatus:         node.LastUnlockStatus,
		LastInspectionID:     node.LastInspectionID,
		LastInspectionStatus: node.LastInspectionStatus,
	}
	// inspection* describes the newest inspection report that carried
	// ai_unlock, which is exactly the report the list sorts by. Falling back to
	// the latest inspection row keeps pre-P2-A nodes readable.
	nr.InspectionUnlockStatus, nr.InspectionGranted, nr.InspectionTotal = inspectionUnlockProjection(node)
	for _, detail := range node.TagDetails {
		nr.TagDetails = append(nr.TagDetails, tagDetailResponse{
			Key:        detail.Key,
			Origin:     detail.Origin,
			Confidence: detail.Confidence,
		})
	}
	for _, source := range node.Sources {
		nr.Sources = append(nr.Sources, nodeSourceResponse{
			ID:         source.ID,
			Name:       source.Name,
			Kind:       source.Kind,
			Category:   source.Category,
			ExpiresAt:  formatOptionalTime(source.ExpiresAt),
			Active:     source.Active,
			LastSeenAt: source.LastSeenAt.UTC().Format(time.RFC3339),
		})
	}
	if node.PrimarySource != nil {
		nr.PrimarySource = &nodeSourceSummary{
			ID:        node.PrimarySource.ID,
			Name:      node.PrimarySource.Name,
			Kind:      node.PrimarySource.Kind,
			Category:  node.PrimarySource.Category,
			ExpiresAt: formatOptionalTime(node.PrimarySource.ExpiresAt),
		}
	}
	if node.NextProbeAt != nil {
		nr.NextProbeAt = node.NextProbeAt.UTC().Format(time.RFC3339)
	}
	if node.LastSuccessAt != nil {
		nr.LastSuccessAt = node.LastSuccessAt.UTC().Format(time.RFC3339)
	}
	if node.LastInspectionAt != nil {
		nr.LastInspectionAt = node.LastInspectionAt.UTC().Format(time.RFC3339)
	}
	if node.LastProbeOK != nil {
		v := *node.LastProbeOK
		nr.LastProbeOK = &v
	}
	if node.LastProbeAt != nil {
		nr.LastProbeAt = node.LastProbeAt.UTC().Format(time.RFC3339)
	}
	if node.LastCheckedAt != nil {
		nr.LastCheckedAt = node.LastCheckedAt.UTC().Format(time.RFC3339)
	}
	return nr
}

// inspectionUnlockProjection resolves the inspection unlock values shown in
// the node list, detail view and export. Whenever the maintenance path has
// written an unlock rank it has also written granted, and those are exactly the
// values the server sorts unlock and unlock_count by, so they win: the visible
// order always agrees with the visible values. Total is optional — a report
// without a parseable total keeps it NULL — so the projection still returns the
// maintained granted/status and leaves the denominator absent instead of
// falling back to a newer inspection row that may not carry ai_unlock at all.
// Only nodes with no maintained rank use the latest inspection row, preserving
// the pre-P2-A behavior.
func inspectionUnlockProjection(node model.Node) (status string, granted, total *int) {
	if node.MetricUnlockRank != nil {
		g := 0
		if node.MetricUnlockGranted != nil {
			g = *node.MetricUnlockGranted
		}
		switch *node.MetricUnlockRank {
		case 0:
			status = "granted"
		case 1:
			status = "partial"
		case 2:
			status = "blocked"
		default:
			status = "unknown"
		}
		if node.MetricUnlockTotal != nil {
			t := *node.MetricUnlockTotal
			return status, &g, &t
		}
		return status, &g, nil
	}
	status = node.InspectionUnlockStatus
	if node.LastInspectionTotal > 0 {
		g := node.LastInspectionGranted
		t := node.LastInspectionTotal
		return status, &g, &t
	}
	return status, nil, nil
}

func (s *Server) handleListIngestErrors(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed < 1 || parsed > 500 {
			writeAPIError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = parsed
	}
	errorsList, err := s.catalog.ListIngestErrors(r.Context(), scope, r.URL.Query().Get("sourceId"), limit)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	out := make([]ingestErrorResponse, 0, len(errorsList))
	for _, e := range errorsList {
		out = append(out, ingestErrorResponse{
			ID:           e.ID,
			SourceID:     e.SourceID,
			RawEntry:     e.RawEntry,
			ErrorCode:    e.ErrorCode,
			ErrorMessage: e.ErrorMessage,
			OccurredAt:   e.OccurredAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"errors": out})
}

func (s *Server) writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, model.ErrNotFound) {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "resource not found")
		return
	}
	if errors.Is(err, model.ErrInvalidQuery) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	if errors.Is(err, model.ErrInvalidGroupBy) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_group_by", err.Error())
		return
	}
	if errors.Is(err, model.ErrInvalidGroup) {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_group", err.Error())
		return
	}
	s.logger.Error("api store error", "error", err, "request_id", requestIDFrom(r.Context()))
	writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
}

func toSourceResponse(s model.Source) sourceResponse {
	out := sourceResponse{
		ID:                  s.ID,
		Name:                s.Name,
		NamePrefix:          s.NamePrefix,
		Kind:                s.Kind,
		URL:                 s.URL,
		Visibility:          s.Visibility,
		TrustClass:          s.TrustClass,
		Category:            s.Category,
		RefreshIntervalSec:  s.RefreshIntervalSec,
		RefreshCron:         s.RefreshCron,
		ScheduleEnabled:     s.ScheduleEnabled,
		UserAgent:           s.UserAgent,
		Headers:             s.Headers,
		Note:                s.Note,
		NameFilter:          s.NameFilter,
		NameExclude:         s.NameExclude,
		ProtocolAllow:       s.ProtocolAllow,
		ProtocolDeny:        s.ProtocolDeny,
		Logo:                s.Logo,
		GroupName:           s.GroupName,
		ParseUsage:          s.ParseUsage,
		InsecureTLS:         s.InsecureTLS,
		RecheckAfterRefresh: s.RecheckAfterRefresh,
		AutoCountry:         s.AutoCountry,
		NameReplacements:    s.NameReplacements,
		UniqueNames:         s.UniqueNames,
		ProxyNodeID:         s.ProxyNodeID,
		Enabled:             s.Enabled,
		ArchivedAt:          formatOptionalTime(s.ArchivedAt),
		LastError:           s.LastError,
		ConsecutiveFailures: s.ConsecutiveFailures,
		LatestEntryCount:    s.LatestEntryCount,
		LatestErrorCount:    s.LatestErrorCount,
		ActiveSightings:     s.ActiveSightings,
		ProbeTrafficBudget:  s.ProbeTrafficBudgetBytes,
		NoSpeedtest:         s.NoSpeedtest,
		HealthState:         ingest.HealthState(s.ConsecutiveFailures, s.LastSuccessAt, time.Now()),
		FetchSuccessRate24h: s.FetchSuccessRate24h,
	}
	if s.LatestEntryCount > 0 {
		out.DeliveryYield = math.Min(1, float64(s.ActiveSightings)/float64(s.LatestEntryCount))
	}
	if s.LastFetchAt != nil {
		out.LastFetchAt = s.LastFetchAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if s.LastSuccessAt != nil {
		out.LastSuccessAt = s.LastSuccessAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if s.ExpiresAt != nil {
		out.ExpiresAt = s.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if s.ScheduleEnabled {
		if due := ingest.NextFetchAt(s.LastFetchAt, s.RefreshIntervalSec, s.ConsecutiveFailures, time.Now(), 0.5); !due.IsZero() {
			out.NextFetchAt = due.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
	}
	out.QuotaBytes = s.QuotaBytes
	out.UsedBytes = s.UsedBytes
	return out
}

func trimmedPtr(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

var sourceHeaderNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

var sourceAllowedProtocols = map[string]bool{
	"http": true, "https": true, "socks5": true, "ss": true, "vmess": true,
	"vless": true, "trojan": true, "hysteria2": true, "tuic": true, "anytls": true,
}

func validateSourceManagement(headers map[string]string, nameFilter string, allow, deny []string) (map[string]string, string, []string, []string, error) {
	cleanHeaders := make(map[string]string, len(headers))
	if len(headers) > 20 {
		return nil, "", nil, nil, errors.New("at most 20 custom headers are allowed")
	}
	for key, value := range headers {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" && value == "" {
			continue
		}
		if !sourceHeaderNamePattern.MatchString(key) {
			return nil, "", nil, nil, fmt.Errorf("invalid header name %q", key)
		}
		switch strings.ToLower(key) {
		case "host", "content-length", "transfer-encoding", "connection", "user-agent",
			"if-none-match", "if-modified-since":
			return nil, "", nil, nil, fmt.Errorf("header %q is managed by the source settings", key)
		}
		if len(value) > 1024 || strings.ContainsAny(value, "\r\n") {
			return nil, "", nil, nil, fmt.Errorf("invalid value for header %q", key)
		}
		cleanHeaders[key] = value
	}

	nameFilter, err := validateSourceRegex("name filter", nameFilter)
	if err != nil {
		return nil, "", nil, nil, err
	}

	normalize := func(values []string) ([]string, error) {
		seen := make(map[string]bool, len(values))
		out := make([]string, 0, len(values))
		for _, raw := range values {
			value := strings.ToLower(strings.TrimSpace(raw))
			if value == "" {
				continue
			}
			if !sourceAllowedProtocols[value] {
				return nil, fmt.Errorf("unsupported protocol %q", value)
			}
			if seen[value] {
				continue
			}
			seen[value] = true
			out = append(out, value)
		}
		return out, nil
	}
	cleanAllow, err := normalize(allow)
	if err != nil {
		return nil, "", nil, nil, err
	}
	cleanDeny, err := normalize(deny)
	if err != nil {
		return nil, "", nil, nil, err
	}
	for _, protocol := range cleanAllow {
		for _, blocked := range cleanDeny {
			if protocol == blocked {
				return nil, "", nil, nil, fmt.Errorf("protocol %q cannot be both allowed and denied", protocol)
			}
		}
	}
	return cleanHeaders, nameFilter, cleanAllow, cleanDeny, nil
}

func validateSourceRegex(label, raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	if len(cleaned) > 256 {
		return "", fmt.Errorf("%s exceeds 256 characters", label)
	}
	if cleaned != "" {
		if _, err := regexp.Compile(cleaned); err != nil {
			return "", fmt.Errorf("invalid %s: %w", label, err)
		}
	}
	return cleaned, nil
}

var (
	sourceLogoScheme    = regexp.MustCompile(`^data:image/(png|jpeg|webp|x-icon|vnd\.microsoft\.icon);base64,[A-Za-z0-9+/=]+$`)
	faviconLinkTagRegex = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	linkRelRegex        = regexp.MustCompile(`(?i)\brel\s*=\s*["']([^"']+)["']`)
	linkHrefRegex       = regexp.MustCompile(`(?i)\bhref\s*=\s*["']([^"']+)["']`)
)

func validateSourceBranding(logo, groupName string, replacements []model.NameReplacement) (string, string, []model.NameReplacement, error) {
	logo = strings.TrimSpace(logo)
	if logo != "" {
		if len(logo) > 160*1024 {
			return "", "", nil, errors.New("logo exceeds 160 KB")
		}
		switch {
		case strings.HasPrefix(logo, "emoji:"):
			glyph := strings.TrimSpace(strings.TrimPrefix(logo, "emoji:"))
			if glyph == "" || len(glyph) > 32 || strings.ContainsAny(glyph, "<>\"'\r\n\t") {
				return "", "", nil, errors.New("invalid emoji logo")
			}
			logo = "emoji:" + glyph
		case strings.HasPrefix(logo, "https://"), sourceLogoScheme.MatchString(logo):
		default:
			return "", "", nil, errors.New("logo must be an https URL, emoji:, or PNG/JPEG/WebP/ICO data URL")
		}
	}
	groupName = strings.TrimSpace(groupName)
	if len(groupName) > 64 {
		return "", "", nil, errors.New("group name exceeds 64 characters")
	}
	if len(replacements) > 20 {
		return "", "", nil, errors.New("at most 20 name replacements are allowed")
	}
	clean := make([]model.NameReplacement, 0, len(replacements))
	for _, item := range replacements {
		pattern := strings.TrimSpace(item.Pattern)
		if pattern == "" {
			continue
		}
		if _, err := regexp.Compile(pattern); err != nil {
			return "", "", nil, fmt.Errorf("invalid name replacement pattern %q: %w", pattern, err)
		}
		replacement := item.Replacement
		if len(replacement) > 200 || strings.ContainsAny(replacement, "\r\n") {
			return "", "", nil, fmt.Errorf("invalid name replacement for %q", pattern)
		}
		clean = append(clean, model.NameReplacement{Pattern: pattern, Replacement: replacement})
	}
	return logo, groupName, clean, nil
}

func (s *Server) handleFetchSourceFavicon(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_url", "a valid http or https URL is required")
		return
	}
	guard := netguard.New(netguard.Config{
		Dialer: &net.Dialer{Timeout: 6 * time.Second},
	})
	if err := guard.CheckHostname(parsed.Hostname()); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "blocked_host", "target host is not allowed")
		return
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           guard.DialContext,
			TLSHandshakeTimeout:   6 * time.Second,
			ResponseHeaderTimeout: 6 * time.Second,
		},
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			return guard.CheckHostname(nextReq.URL.Hostname())
		},
	}

	originURL := &url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: "/"}
	candidates := make([]string, 0, 6)
	seen := map[string]bool{}
	appendCandidate := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		resolved, rerr := originURL.Parse(raw)
		if rerr != nil || (resolved.Scheme != "http" && resolved.Scheme != "https") {
			return
		}
		finalStr := resolved.String()
		if !seen[finalStr] {
			seen[finalStr] = true
			candidates = append(candidates, finalStr)
		}
	}

	if pageReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, originURL.String(), nil); err == nil {
		pageReq.Header.Set("User-Agent", "HaoMesh/1.0 FaviconFetcher")
		if resp, err := client.Do(pageReq); err == nil {
			htmlBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
			_ = resp.Body.Close()
			for _, tag := range faviconLinkTagRegex.FindAllString(string(htmlBytes), 40) {
				relMatch := linkRelRegex.FindStringSubmatch(tag)
				hrefMatch := linkHrefRegex.FindStringSubmatch(tag)
				if len(relMatch) < 2 || len(hrefMatch) < 2 {
					continue
				}
				rel := strings.ToLower(relMatch[1])
				if strings.Contains(rel, "icon") {
					appendCandidate(hrefMatch[1])
				}
			}
		}
	}
	appendCandidate("/favicon.png")
	appendCandidate("/apple-touch-icon.png")
	appendCandidate("/favicon.ico")

	for _, candidate := range candidates {
		iconReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, candidate, nil)
		if err != nil {
			continue
		}
		iconReq.Header.Set("User-Agent", "HaoMesh/1.0 FaviconFetcher")
		resp, err := client.Do(iconReq)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 120*1024+1))
		contentType := resp.Header.Get("Content-Type")
		status := resp.StatusCode
		_ = resp.Body.Close()
		if readErr != nil || status < 200 || status >= 300 || len(data) == 0 || len(data) > 120*1024 {
			continue
		}
		mimeType := normalizeFaviconMime(contentType, data)
		if mimeType == "" {
			continue
		}
		dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
		if !sourceLogoScheme.MatchString(dataURL) {
			continue
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"logo":      dataURL,
			"sourceUrl": candidate,
		})
		return
	}

	writeAPIError(w, r, http.StatusNotFound, "favicon_not_found", "could not fetch a supported site icon from this subscription URL")
}

func normalizeFaviconMime(headerType string, body []byte) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(headerType, ";")[0]))
	switch ct {
	case "image/png", "image/jpeg", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
		return ct
	case "image/jpg":
		return "image/jpeg"
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(body), ";")[0]))
	switch detected {
	case "image/png", "image/jpeg", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
		return detected
	}
	// Standard ICO header starts with 00 00 01 00.
	if len(body) >= 4 && body[0] == 0 && body[1] == 0 && body[2] == 1 && body[3] == 0 {
		return "image/x-icon"
	}
	return ""
}

func validKind(kind string) bool {
	switch kind {
	case "subscription_url", "file", "api", "manual":
		return true
	default:
		return false
	}
}

func validTrustClass(trust string) bool {
	switch trust {
	case "T0", "T1", "T2", "T3", "T4":
		return true
	default:
		return false
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}
