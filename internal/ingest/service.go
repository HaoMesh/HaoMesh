package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"haomesh/internal/countryinfer"
	"haomesh/internal/domain"
	"haomesh/internal/model"
	"haomesh/internal/protocol"
	"haomesh/internal/secret"
	"haomesh/internal/tenancy"
)

type Service struct {
	repo         Store
	identityKey  []byte
	secrets      *secret.Box
	secretErr    error
	logger       *slog.Logger
	allowPrivate bool
	nodeFetcher  NodeFetcher
}

// SetNodeFetcher wires the optional proxy-download implementation.
func (s *Service) SetNodeFetcher(fetcher NodeFetcher) {
	s.nodeFetcher = fetcher
}

// NewService keeps the original constructor. It derives the credential
// envelope key from identityKey, which is acceptable for development but not
// for production; use NewServiceWithSecretKey there.
func NewService(repo Store, identityKey []byte, logger *slog.Logger) *Service {
	return NewServiceWithSecretKey(repo, identityKey, nil, logger)
}

// NewServiceWithSecretKey builds the ingest service with a dedicated credential
// envelope key. When secretKey is empty it falls back to identityKey and logs a
// warning; production must set a separate key so identity rotation and
// credential-key rotation stay independent.
func NewServiceWithSecretKey(repo Store, identityKey, secretKey []byte, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	material := secretKey
	if len(material) == 0 {
		material = identityKey
		logger.Warn("node secret key is not configured; falling back to the tenant identity key (development only)")
	}
	box, err := secret.New(material)
	if err != nil {
		logger.Error("initialize node secret box", "error", err)
		return &Service{repo: repo, identityKey: identityKey, secretErr: err, logger: logger}
	}
	return &Service{repo: repo, identityKey: identityKey, secrets: box, logger: logger}
}

type Result struct {
	SourceID    string   `json:"sourceId"`
	SnapshotID  string   `json:"snapshotId"`
	Format      string   `json:"format"`
	Nodes       int      `json:"nodes"`
	Sightings   int      `json:"sightings"`
	Errors      int      `json:"errors"`
	NotModified bool     `json:"notModified,omitempty"`
	NodeIDs     []string `json:"-"`
}

type snapshotMeta struct {
	ETag          string
	LastModified  string
	ContentType   string
	HTTPStatus    int
	QuotaBytes    *int64
	UsedBytes     *int64
	UploadBytes   *int64
	DownloadBytes *int64
	ExpiresAt     *time.Time
	FetchedAt     time.Time
}

// nodeCredentials is the only credential material persisted for rendering.
// Transport/security parameters stay in the nodes table; Source and Display
// names never enter the envelope. The JSON is encrypted before it reaches the
// store and is never logged.
type nodeCredentials struct {
	Method   string `json:"method,omitempty"`
	UUID     string `json:"uuid,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Flow     string `json:"flow,omitempty"`
}

// ImportContent parses manually supplied content, upserts nodes and sightings,
// and records per-entry errors. It is idempotent: re-importing the same nodes
// only updates last_seen.
func (s *Service) ImportContent(ctx context.Context, scope tenancy.Scope, sourceID, content string) (Result, error) {
	return s.importContent(ctx, scope, sourceID, content, snapshotMeta{})
}

// applyDerivedSourceActions runs opt-in source side effects after a successful
// import: name-derived country fallback and immediate probe requeue.
func (s *Service) applyDerivedSourceActions(ctx context.Context, scope tenancy.Scope, source *model.Source, nodeIDs, entryNames []string) {
	if source.AutoCountry {
		updates := make([]model.NodeCountry, 0, len(nodeIDs))
		for i, nodeID := range nodeIDs {
			if i >= len(entryNames) {
				break
			}
			if country := countryinfer.Infer(entryNames[i]); country != "" {
				updates = append(updates, model.NodeCountry{NodeID: nodeID, Country: country})
			}
		}
		if len(updates) > 0 {
			if _, err := s.repo.SetNodeCountriesIfEmpty(ctx, scope, updates); err != nil && s.logger != nil {
				s.logger.Warn("apply inferred countries", "source_id", source.ID, "error", err)
			}
		}
	}
	if source.RecheckAfterRefresh {
		if _, err := s.repo.RequeueProbeSchedules(ctx, scope, nodeIDs); err != nil && s.logger != nil {
			s.logger.Warn("requeue probes after refresh", "source_id", source.ID, "error", err)
		}
	}
}

// BackfillCountries fills empty measured countries for one source using each
// node's latest active sighting name. It never overwrites a measured country.
func (s *Service) BackfillCountries(ctx context.Context, scope tenancy.Scope, sourceID string) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if _, err := s.repo.GetSource(ctx, scope, sourceID); err != nil {
		return 0, err
	}
	nodes, err := s.repo.ListNodesMissingCountry(ctx, scope, sourceID, 20000)
	if err != nil {
		return 0, err
	}
	updates := make([]model.NodeCountry, 0, len(nodes))
	for _, node := range nodes {
		if country := countryinfer.Infer(node.Name); country != "" {
			updates = append(updates, model.NodeCountry{NodeID: node.NodeID, Country: country})
		}
	}
	if len(updates) == 0 {
		return 0, nil
	}
	return s.repo.SetNodeCountriesIfEmpty(ctx, scope, updates)
}

func (s *Service) importContent(ctx context.Context, scope tenancy.Scope, sourceID, content string, meta snapshotMeta) (Result, error) {
	var result Result
	if strings.TrimSpace(content) == "" {
		return result, fmt.Errorf("content is empty")
	}
	source, err := s.repo.GetSource(ctx, scope, sourceID)
	if err != nil {
		return result, err
	}
	if !source.Enabled || source.ArchivedAt != nil {
		return result, fmt.Errorf("source is disabled")
	}
	if s.secretErr != nil {
		return result, fmt.Errorf("node secret configuration: %w", s.secretErr)
	}
	if s.secrets == nil {
		return result, fmt.Errorf("node secret box is not configured")
	}

	filter, err := newEntryFilter(source)
	if err != nil {
		return result, err
	}
	names, err := newNameProcessor(source)
	if err != nil {
		return result, err
	}
	entries, format := detectEntries(content)
	now := meta.FetchedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	contentType := meta.ContentType
	if contentType == "" {
		contentType = format
	}
	contentHash := sha256.Sum256([]byte(content))
	// The snapshot preserves the original payload for traceability, but the
	// raw subscription body contains node credentials. It is sealed with the
	// node-secret envelope and stored in content_ref; the legacy plaintext
	// content column stays NULL. ContentHash is computed over the original
	// payload, and text sanitization (NUL/invalid UTF-8) happens before sealing
	// so malformed bytes can never abort source creation with SQLSTATE 22021.
	snapshotID := uuid.NewString()
	sealedContentRef, err := s.sealSnapshotContent(scope, snapshotID, content)
	if err != nil {
		return result, err
	}
	snapshot := model.Snapshot{
		ID:          snapshotID,
		TenantID:    scope.TenantID,
		SourceID:    sourceID,
		Status:      "success",
		HTTPStatus:  meta.HTTPStatus,
		ETag:        sanitizeDBText(meta.ETag),
		ContentType: sanitizeDBText(contentType),
		ContentHash: hex.EncodeToString(contentHash[:]),
		ContentRef:  sealedContentRef,
		SizeBytes:   int64(len(content)),
		FetchedAt:   now,
	}
	snap, err := s.repo.CreateSnapshot(ctx, scope, snapshot)
	if err != nil {
		return result, err
	}

	nodes := make([]model.NodeInput, 0, len(entries))
	sightings := make([]model.SightingInput, 0, len(entries))
	ingestErrors := make([]model.IngestErrorInput, 0)
	nodeEntryNames := make([]string, 0, len(entries))
	filtered := 0

	for _, entry := range entries {
		if filter.skip(entry) {
			filtered++
			continue
		}
		// rawJSON must never fall back to a non-JSON fmt.Stringer form: the
		// result goes through $6::jsonb, and invalid JSON (for example a Clash
		// proxy carrying .nan/.inf, which yaml.v3 decodes to float64 NaN/Inf)
		// aborts the whole source transaction with SQLSTATE 22P02.
		raw, rawErr := rawJSON(entry.Raw)
		// Every per-entry failure is recorded through this helper so a
		// malformed parser message or raw payload can never abort the
		// ingest_errors insert, which is a text column.
		recordError := func(code, message string) {
			ingestErrors = append(ingestErrors, model.IngestErrorInput{
				RawEntry:     sanitizeDBText(redactRawEntry(raw)),
				ErrorCode:    code,
				ErrorMessage: sanitizeDBText(message),
			})
		}
		if entry.Err != nil {
			recordError("parse_entry_failed", entry.Err.Error())
			continue
		}
		if entry.Node == nil {
			recordError("empty_entry", "parser returned no node")
			continue
		}
		if err := entry.Node.Validate(); err != nil {
			recordError("validation_failed", err.Error())
			continue
		}
		// The raw payload is stored in sightings.raw_entry (jsonb). Skip only
		// this entry when it cannot be represented as JSON instead of passing a
		// non-JSON string to PostgreSQL and rolling back every healthy entry.
		if rawErr != nil {
			recordError("invalid_raw_entry", fmt.Sprintf("raw entry is not valid JSON: %v", rawErr))
			continue
		}
		// PostgreSQL text rejects NUL bytes and invalid UTF-8. A malformed
		// source entry must become a per-entry error rather than aborting the
		// whole source transaction.
		if !postgresTextSafe(entry.Node.Server) {
			recordError("invalid_server", "server must be valid UTF-8 and must not contain NUL bytes")
			continue
		}
		// The endpoint btree key stores the raw server, so an over-long host
		// would abort the whole source transaction. Reject only that entry.
		if utf8.RuneCountInString(entry.Node.Server) > maxServerRunes {
			recordError("invalid_server", fmt.Sprintf("server exceeds %d characters", maxServerRunes))
			continue
		}
		// name_in_source is stored verbatim in a text column.
		if !postgresTextSafe(entry.Name) {
			recordError("invalid_name", "name must be valid UTF-8 and must not contain NUL bytes")
			continue
		}
		transportJSON, err := marshalJSON(entry.Node.Transport)
		if err != nil {
			recordError("invalid_transport", fmt.Sprintf("marshal transport: %v", err))
			continue
		}
		securityJSON, err := marshalJSON(entry.Node.Security)
		if err != nil {
			recordError("invalid_security", fmt.Sprintf("marshal security: %v", err))
			continue
		}
		muxJSON, err := marshalJSON(entry.Node.Mux)
		if err != nil {
			recordError("invalid_mux", fmt.Sprintf("marshal mux: %v", err))
			continue
		}
		extraJSON, err := marshalJSON(entry.Node.Extra)
		if err != nil {
			recordError("invalid_extra", fmt.Sprintf("marshal extra: %v", err))
			continue
		}
		// jsonb rejects the \u0000 escape that json.Marshal emits for NUL
		// bytes. Catch it before the upsert so one bad entry cannot roll back
		// the whole source.
		if field, ok := firstJSONNullField(transportJSON, securityJSON, muxJSON, extraJSON); ok {
			recordError("invalid_"+field, field+" contains a NUL byte")
			continue
		}
		// raw_entry is stored as jsonb and may contain fields the parser
		// dropped (unknown keys, options), so check the marshaled document.
		if containsJSONNullEscape(raw) {
			recordError("invalid_raw_entry", "raw entry contains a NUL byte")
			continue
		}
		identity, err := domain.ComputeIdentity(scope.TenantID, entry.Node, s.identityKey)
		if err != nil {
			recordError("identity_failed", err.Error())
			continue
		}
		nodeID := uuid.NewString()
		fingerprint, err := domain.CredentialFingerprint(scope.TenantID, entry.Node, s.identityKey)
		if err != nil {
			recordError("fingerprint_failed", err.Error())
			continue
		}
		credentialJSON, err := json.Marshal(nodeCredentials{
			Method:   entry.Node.Method,
			UUID:     entry.Node.UUID,
			Username: entry.Node.Username,
			Password: entry.Node.Password,
			Flow:     entry.Node.Flow,
		})
		if err != nil {
			return result, fmt.Errorf("marshal node credentials: %w", err)
		}
		ciphertext, nonce, keyVersion, err := s.secrets.Seal(
			credentialJSON, secret.CredentialAssociatedData(scope.TenantID, fingerprint))
		if err != nil {
			return result, fmt.Errorf("encrypt node credentials: %w", err)
		}
		index := len(nodes)
		nodes = append(nodes, model.NodeInput{
			ID:                    nodeID,
			IdentityHash:          identity,
			Protocol:              entry.Node.Protocol,
			Server:                entry.Node.Server,
			Port:                  entry.Node.Port,
			TransportJSON:         transportJSON,
			SecurityJSON:          securityJSON,
			MuxJSON:               muxJSON,
			ExtraJSON:             extraJSON,
			DisplayName:           names.apply(displayName(sourceDisplayPrefix(source.NamePrefix, source.Name), entry.Node)),
			Visibility:            source.Visibility,
			TrustClass:            source.TrustClass,
			SecretCiphertext:      ciphertext,
			SecretNonce:           nonce,
			SecretKeyVersion:      keyVersion,
			CredentialFingerprint: fingerprint,
		})
		sightings = append(sightings, model.SightingInput{
			NodeIndex:  index,
			Name:       entry.Name,
			RawEntry:   redactRawEntry(raw),
			TrustClass: source.TrustClass,
			Visibility: source.Visibility,
		})
	}

	if len(entries) == 0 {
		ingestErrors = append(ingestErrors, model.IngestErrorInput{
			RawEntry:     "",
			ErrorCode:    "empty_source",
			ErrorMessage: "no proxy entries found",
		})
	}
	status := "success"
	if len(nodes) == 0 && filtered == 0 {
		status = "parse_error"
	}

	applied, err := s.repo.Apply(ctx, scope, sourceID, snap.ID, nodes, sightings, ingestErrors)
	if err != nil {
		_ = s.repo.UpdateSnapshotResult(ctx, scope, snap.ID, "parse_error", len(entries), len(ingestErrors))
		_ = s.repo.UpdateFetchState(ctx, scope, sourceID, model.FetchState{
			FetchedAt:           now,
			Success:             false,
			LastError:           sanitizeDBText(err.Error()),
			ConsecutiveFailures: source.ConsecutiveFailures + 1,
			QuotaBytes:          meta.QuotaBytes,
			UsedBytes:           meta.UsedBytes,
			UploadBytes:         meta.UploadBytes,
			DownloadBytes:       meta.DownloadBytes,
			ExpiresAt:           meta.ExpiresAt,
		})
		return result, err
	}

	_ = s.repo.UpdateSnapshotResult(ctx, scope, snap.ID, status, len(entries), len(ingestErrors))
	if err := s.repo.ApplySystemTagsForNodes(ctx, scope, sourceID, applied.NodeIDs); err != nil {
		return result, fmt.Errorf("apply system tags: %w", err)
	}
	s.applyDerivedSourceActions(ctx, scope, source, applied.NodeIDs, nodeEntryNames)
	lastError := ""
	if len(ingestErrors) > 0 {
		lastError = fmt.Sprintf("%d entries failed", len(ingestErrors))
	}
	success := len(nodes) > 0 || filtered > 0
	failures := 0
	if !success {
		failures = source.ConsecutiveFailures + 1
	}
	if err := s.repo.UpdateFetchState(ctx, scope, sourceID, model.FetchState{
		FetchedAt:           now,
		Success:             success,
		ETag:                meta.ETag,
		LastModified:        meta.LastModified,
		LastError:           lastError,
		ConsecutiveFailures: failures,
		QuotaBytes:          meta.QuotaBytes,
		UsedBytes:           meta.UsedBytes,
		UploadBytes:         meta.UploadBytes,
		DownloadBytes:       meta.DownloadBytes,
		ExpiresAt:           meta.ExpiresAt,
	}); err != nil {
		s.logger.Warn("update source fetch state", "source_id", sourceID, "error", err)
	}

	result = Result{
		SourceID:   sourceID,
		SnapshotID: snap.ID,
		Format:     format,
		Nodes:      applied.Nodes,
		Sightings:  applied.Sightings,
		Errors:     applied.Errors,
		NodeIDs:    applied.NodeIDs,
	}
	s.logger.Info("ingest completed",
		"source_id", sourceID, "format", format, "nodes", result.Nodes, "errors", result.Errors)
	return result, nil
}

func detectEntries(content string) ([]protocol.ParsedEntry, string) {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "[") {
		if entries, err := parseSingBoxArray(trimmed); err == nil {
			return entries, "singbox-json-array"
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		if strings.Contains(trimmed, `"outbounds"`) {
			if strings.Contains(trimmed, `"settings"`) && strings.Contains(trimmed, `"protocol"`) {
				return protocol.ParseV2RayEntries([]byte(trimmed)), "v2ray-json"
			}
			return protocol.ParseSingBoxEntries([]byte(trimmed)), "singbox-json"
		}
		if strings.Contains(trimmed, `"proxies"`) {
			return protocol.ParseClashEntries([]byte(trimmed)), "clash-json"
		}
		if strings.Contains(trimmed, `"servers"`) {
			if entries, err := parseSIP008(trimmed); err == nil {
				return entries, "sip008"
			}
		}
		return []protocol.ParsedEntry{{Err: fmt.Errorf("unrecognized JSON format")}}, "json"
	}
	if strings.Contains(trimmed, "proxies:") {
		return protocol.ParseClashEntries([]byte(trimmed)), "clash-yaml"
	}
	if decoded, err := decodeAnyBase64(trimmed); err == nil {
		text := string(decoded)
		if strings.Contains(text, "proxies:") {
			return protocol.ParseClashEntries(decoded), "base64-clash-yaml"
		}
		if strings.Contains(text, "://") {
			return parseLinks(text), "base64-links"
		}
	}
	return parseLinks(trimmed), "links"
}

func parseSingBoxArray(text string) ([]protocol.ParsedEntry, error) {
	var outbounds []map[string]any
	if err := json.Unmarshal([]byte(text), &outbounds); err != nil {
		return nil, err
	}
	out := make([]protocol.ParsedEntry, 0, len(outbounds))
	for _, raw := range outbounds {
		typ := strings.ToLower(jsonString(raw["type"]))
		switch typ {
		case "direct", "block", "dns", "selector", "urltest":
			continue
		}
		node, tag, err := protocol.ParseSingBoxOutbound(raw)
		out = append(out, protocol.ParsedEntry{Node: node, Name: tag, Raw: raw, Err: err})
	}
	return out, nil
}

func parseLinks(text string) []protocol.ParsedEntry {
	lines := strings.Split(text, "\n")
	out := make([]protocol.ParsedEntry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.Contains(line, "://") {
			if node, err := parsePlainProxy(line); err == nil {
				out = append(out, protocol.ParsedEntry{
					Node: node,
					Name: "",
					Raw:  map[string]string{"plain": line},
				})
				continue
			}
		}
		node, name, err := protocol.Parse(line)
		out = append(out, protocol.ParsedEntry{
			Node: node,
			Name: name,
			Raw:  map[string]string{"link": line},
			Err:  err,
		})
	}
	return out
}

func parsePlainProxy(line string) (*domain.Node, error) {
	parts := strings.Split(line, ":")
	if len(parts) != 2 && len(parts) != 4 {
		return nil, fmt.Errorf("not host:port or host:port:user:pass")
	}
	host := strings.TrimSpace(parts[0])
	port, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || host == "" || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid plain proxy endpoint")
	}
	node := &domain.Node{
		Protocol: "http",
		Server:   host,
		Port:     port,
		Extra:    map[string]string{},
	}
	if len(parts) == 4 {
		node.Username = parts[2]
		node.Password = parts[3]
	}
	return node, nil
}

func parseSIP008(text string) ([]protocol.ParsedEntry, error) {
	var doc struct {
		Servers []map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	out := make([]protocol.ParsedEntry, 0, len(doc.Servers))
	for _, server := range doc.Servers {
		node := &domain.Node{
			Protocol: "ss",
			Server:   jsonString(server["server"]),
			Port:     jsonInt(server["server_port"]),
			Method:   jsonString(server["method"]),
			Password: jsonString(server["password"]),
			Extra:    map[string]string{},
		}
		out = append(out, protocol.ParsedEntry{
			Node: node,
			Name: jsonString(server["remarks"]),
			Raw:  server,
		})
	}
	return out, nil
}

// maxDisplayNameRunes matches the nodes_display_name_len_check constraint in
// migration 000028. Display names are generated from the source name and
// server, both of which can be arbitrarily long; truncating by rune here keeps
// the btree key bounded so ingest can never fail on an index row.
const maxDisplayNameRunes = 200

// maxServerRunes matches the nodes_server_len_check constraint in migration
// 000029. Server values are not truncated: changing the endpoint would change
// the node identity, so an over-long entry becomes a per-entry error instead.
const maxServerRunes = 255

func sourceDisplayPrefix(prefix, fallback string) string {
	if trimmed := strings.TrimSpace(prefix); trimmed != "" {
		return trimmed
	}
	return fallback
}

func displayName(sourceName string, node *domain.Node) string {
	name := strings.TrimSpace(sourceName)
	if name == "" {
		name = "node"
	}
	// display_name is a text column; source names are not validated for
	// PostgreSQL text, so normalize before the value reaches the upsert.
	name = sanitizeDBText(name)
	return truncateRunes(fmt.Sprintf("%s-%s-%s:%d", name, node.Protocol, node.Server, node.Port), maxDisplayNameRunes)
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// postgresTextSafe reports whether s can be stored in a PostgreSQL text
// column. PostgreSQL rejects NUL bytes (SQLSTATE 22021) and invalid UTF-8.
func postgresTextSafe(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\x00')
}

// sanitizeDBText makes s storable in a text column while preserving valid
// content. Invalid UTF-8 and NUL bytes are replaced with U+FFFD so a malformed
// parser error or derived label cannot abort the surrounding transaction.
func sanitizeDBText(s string) string {
	replacement := string(utf8.RuneError)
	s = strings.ToValidUTF8(s, replacement)
	return strings.ReplaceAll(s, "\x00", replacement)
}

// containsJSONNullEscape reports whether marshaled JSON contains a real
// \u0000 escape. PostgreSQL jsonb rejects NUL inside JSON strings (SQLSTATE
// 22P05) and json.Marshal emits \u0000 for every NUL rune, including map keys.
// The backslash parity check avoids matching a literal "\\u0000" sequence.
func containsJSONNullEscape(s string) bool {
	backslashes := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			backslashes++
			continue
		case 'u':
			if backslashes%2 == 1 && i+4 < len(s) && s[i+1:i+5] == "0000" {
				return true
			}
		}
		backslashes = 0
	}
	return false
}

// firstJSONNullField names the first jsonb-bound document carrying a NUL byte.
func firstJSONNullField(transport, security, mux, extra string) (string, bool) {
	fields := [...]struct {
		name string
		doc  string
	}{
		{"transport", transport},
		{"security", security},
		{"mux", mux},
		{"extra", extra},
	}
	for _, f := range fields {
		if containsJSONNullEscape(f.doc) {
			return f.name, true
		}
	}
	return "", false
}

// sealSnapshotContent encrypts the raw subscription body before persistence.
// The snapshot id is part of the envelope AAD so a ciphertext cannot be moved
// to another snapshot or tenant. Plaintext node credentials never reach the
// source_snapshots table.
func (s *Service) sealSnapshotContent(scope tenancy.Scope, snapshotID, content string) (string, error) {
	plain := sanitizeDBText(content)
	ct, nonce, keyVersion, err := s.secrets.Seal([]byte(plain), secret.SnapshotAssociatedData(scope.TenantID, snapshotID))
	if err != nil {
		return "", fmt.Errorf("seal snapshot content: %w", err)
	}
	payload := struct {
		V int    `json:"v"`
		N string `json:"n"`
		C string `json:"c"`
	}{
		V: keyVersion,
		N: base64.StdEncoding.EncodeToString(nonce),
		C: base64.StdEncoding.EncodeToString(ct),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal sealed snapshot: %w", err)
	}
	return "sealed:v1:" + base64.StdEncoding.EncodeToString(raw), nil
}

// redactRawEntry strips credential fields from a raw subscription entry before
// it is stored in sightings.raw_entry or ingest_errors.raw_entry and shown in
// the UI. Non-credential fields (name, type, server, port, ...) stay readable
// for troubleshooting; malformed JSON is replaced rather than persisted raw.
func redactRawEntry(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "[redacted raw entry]"
	}
	redactRawValue(doc)
	out, err := json.Marshal(doc)
	if err != nil {
		return "[redacted raw entry]"
	}
	return string(out)
}

func redactRawValue(v any) {
	switch typed := v.(type) {
	case map[string]any:
		for key, child := range typed {
			if sensitiveRawEntryKey(key) {
				typed[key] = "[redacted]"
				continue
			}
			redactRawValue(child)
		}
	case []any:
		for _, child := range typed {
			redactRawValue(child)
		}
	}
}

func sensitiveRawEntryKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	switch normalized {
	case "password", "passwd", "uuid", "id", "private-key", "public-key",
		"pre-shared-key", "psk", "short-id", "auth", "auth-str",
		"obfs-password", "token", "secret", "username",
		"authorization", "proxy-authorization", "cookie", "set-cookie",
		"api-key", "x-api-key", "x-auth-token", "subscription-key":
		return true
	}
	return false
}

// rawJSON marshals a parsed entry's original payload for sightings.raw_entry.
// It returns an error instead of a human-readable fallback because raw_entry is
// bound to a jsonb column: fmt.Sprintf output for a map with NaN/Inf (common in
// Clash YAML via .nan/.inf) is not JSON and would abort the whole source.
func rawJSON(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func marshalJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeAnyBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, enc := range encodings {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		} else {
			lastErr = err
		}
	}
	return nil, lastErr
}

func jsonString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func jsonInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		var i int
		_, _ = fmt.Sscanf(t, "%d", &i)
		return i
	default:
		return 0
	}
}
