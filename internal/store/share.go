package store

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

const (
	ShareFormatAuto        = model.ShareFormatAuto
	ShareFormatClash       = model.ShareFormatClash
	ShareFormatSingBox     = model.ShareFormatSingBox
	ShareFormatSurge       = model.ShareFormatSurge
	ShareFormatBase64      = model.ShareFormatBase64
	ShareFormatLinks       = model.ShareFormatLinks
	ShareFormatV2ray       = model.ShareFormatV2ray
	ShareFormatStash       = model.ShareFormatStash
	ShareFormatSurfboard   = model.ShareFormatSurfboard
	ShareFormatLoon        = model.ShareFormatLoon
	ShareFormatQuantumultX = model.ShareFormatQuantumultX
	ShareFormatEgern       = model.ShareFormatEgern

	ShareSelectionManual  = model.ShareSelectionManual
	ShareSelectionDynamic = model.ShareSelectionDynamic
	ShareSelectionHybrid  = model.ShareSelectionHybrid

	// DefaultShareMaxNodes bounds a single rendered subscription. The DB CHECK
	// accepts 1..20000; the API defaults to 5000.
	DefaultShareMaxNodes = model.DefaultShareMaxNodes
	MaxShareNodes        = model.MaxShareNodes
	MaxShareExpiryDays   = 3650

	// DeviceLimitWindow is the trailing window used for distinct-device counts.
	DeviceLimitWindow = model.DeviceLimitWindow
	MaxShareDevices   = model.MaxShareDevices
	MaxShareLatencyMs = model.MaxShareLatencyMs
)

var (
	// ErrInvalidShare covers merged-field validation for create/update. The API
	// maps it to 400; callers must not treat it as a storage failure.
	ErrInvalidShare = model.ErrInvalidShare
	// ErrShareRevoked and ErrShareExpired are state conflicts for mutations
	// that would hand out a capability the owner already disabled.
	ErrShareRevoked       = model.ErrShareRevoked
	ErrShareExpired       = model.ErrShareExpired
	ErrSavedQueryNotFound = model.ErrSavedQueryNotFound
)

// Share is a tokenized subscription export. Expression is a snapshot: editing
// the saved query later does not silently change an existing token's output.
// Share is the neutral subscription DTO (see internal/model).
type Share = model.Share

// CreateShareInput is the neutral create DTO (see internal/model).
type CreateShareInput = model.CreateShareInput

// UpdateShareInput is the neutral PATCH DTO (see internal/model).
type UpdateShareInput = model.UpdateShareInput

// ShareAccess is the neutral access DTO (see internal/model).
type ShareAccess = model.ShareAccess

type ShareRepository struct {
	store *Store
}

func NewShareRepository(s *Store) *ShareRepository {
	return &ShareRepository{store: s}
}

func normalizeUUIDList(field string, ids []string, maxLen int) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	if len(ids) > maxLen {
		return nil, fmt.Errorf("%s may contain at most %d items", field, maxLen)
	}
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id, err := parseUUID(field, raw)
		if err != nil {
			return nil, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

func validateOptionalRegex(field, expr string) (string, error) {
	trimmed := strings.TrimSpace(expr)
	if len(trimmed) > 512 {
		return "", fmt.Errorf("%s must be at most 512 characters", field)
	}
	if trimmed != "" {
		if _, err := regexp.Compile("(?i)" + trimmed); err != nil {
			return "", fmt.Errorf("invalid %s: %v", field, err)
		}
	}
	return trimmed, nil
}

func normalizeFormatTemplates(raw map[string]string) (map[string]string, error) {
	if len(raw) == 0 {
		return map[string]string{}, nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		fmtKey := strings.ToLower(strings.TrimSpace(k))
		if !ValidConcreteShareFormat(fmtKey) {
			return nil, fmt.Errorf("formatTemplates contains unsupported format %q", k)
		}
		tid := strings.TrimSpace(v)
		if tid == "" {
			continue
		}
		parsed, err := parseUUID("formatTemplates."+fmtKey, tid)
		if err != nil {
			return nil, err
		}
		out[fmtKey] = parsed
	}
	return out, nil
}

func normalizeSelectionMode(mode string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		return ShareSelectionDynamic, nil
	}
	switch m {
	case ShareSelectionManual, ShareSelectionDynamic, ShareSelectionHybrid:
		return m, nil
	default:
		return "", fmt.Errorf("selectionMode must be manual, dynamic or hybrid")
	}
}

func (r *ShareRepository) Create(ctx context.Context, scope TenantScope, in CreateShareInput) (*Share, error) {
	if len(in.NodeScript) > 64*1024 {
		return nil, fmt.Errorf("%w: nodeScript is too long", ErrInvalidShare)
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("share name is required")
	}
	mode, err := normalizeSelectionMode(in.SelectionMode)
	if err != nil {
		return nil, err
	}
	selectedNodeIDs, err := normalizeUUIDList("selectedNodeIds", in.SelectedNodeIDs, 5000)
	if err != nil {
		return nil, err
	}
	chainIDs, err := normalizeUUIDList("chainIds", in.ChainIDs, 100)
	if err != nil {
		return nil, err
	}
	excludeRegex, err := validateOptionalRegex("excludeRegex", in.ExcludeRegex)
	if err != nil {
		return nil, err
	}
	includeRegex, err := validateOptionalRegex("includeRegex", in.IncludeRegex)
	if err != nil {
		return nil, err
	}
	expression := strings.TrimSpace(in.Expression)
	switch mode {
	case ShareSelectionDynamic:
		if expression == "" {
			return nil, fmt.Errorf("share expression is required")
		}
	case ShareSelectionManual:
		if len(selectedNodeIDs) == 0 && len(chainIDs) == 0 {
			return nil, fmt.Errorf("manual selection requires at least one node or chain")
		}
	case ShareSelectionHybrid:
		if expression == "" && len(selectedNodeIDs) == 0 && len(chainIDs) == 0 {
			return nil, fmt.Errorf("hybrid selection requires a query expression, nodes or chains")
		}
	}
	if !ValidShareFormat(in.Format) {
		return nil, fmt.Errorf("invalid share format %q", in.Format)
	}
	tokenHash := strings.ToLower(strings.TrimSpace(in.TokenHash))
	if !ValidTokenHash(tokenHash) {
		return nil, fmt.Errorf("share token hash must be 64 lowercase hex characters")
	}
	if in.MaxNodes == 0 {
		in.MaxNodes = DefaultShareMaxNodes
	}
	if in.MaxNodes < 1 || in.MaxNodes > MaxShareNodes {
		return nil, fmt.Errorf("share max nodes must be between 1 and %d", MaxShareNodes)
	}
	if in.MaxDevices < 0 || in.MaxDevices > MaxShareDevices {
		return nil, fmt.Errorf("share max devices must be 0 (unlimited) or between 1 and %d", MaxShareDevices)
	}
	if in.MaxLatencyMs < 0 || in.MaxLatencyMs > MaxShareLatencyMs {
		return nil, fmt.Errorf("share max latency must be 0 (no cap) or between 1 and %d ms", MaxShareLatencyMs)
	}
	if expression != "" {
		if _, _, err := query.Build(expression, 2); err != nil {
			return nil, fmt.Errorf("invalid share query expression: %w", err)
		}
	}
	var savedQueryID any
	if in.SavedQueryID != "" {
		id, err := parseUUID("saved query id", in.SavedQueryID)
		if err != nil {
			return nil, err
		}
		savedQueryID = id
		in.SavedQueryID = id
	}
	var templateID any
	cleanTemplateID := strings.TrimSpace(in.TemplateID)
	if cleanTemplateID != "" {
		id, err := parseUUID("template id", cleanTemplateID)
		if err != nil {
			return nil, err
		}
		templateID = id
		cleanTemplateID = id
	}
	formatTemplates, err := normalizeFormatTemplates(in.FormatTemplates)
	if err != nil {
		return nil, err
	}
	formatTemplatesJSON, err := json.Marshal(formatTemplates)
	if err != nil {
		return nil, fmt.Errorf("marshal formatTemplates: %w", err)
	}
	var expiresAt any
	if in.ExpiresAt != nil {
		t := in.ExpiresAt.UTC()
		expiresAt = t
	}
	deduplicate := true
	if in.Deduplicate != nil {
		deduplicate = *in.Deduplicate
	}

	sh := Share{
		ID:              uuid.NewString(),
		TenantID:        scope.TenantID,
		Name:            name,
		Expression:      expression,
		SavedQueryID:    in.SavedQueryID,
		TemplateID:      cleanTemplateID,
		FormatTemplates: formatTemplates,
		SelectionMode:   mode,
		SelectedNodeIDs: selectedNodeIDs,
		ExcludeRegex:    excludeRegex,
		IncludeRegex:    includeRegex,
		Deduplicate:     deduplicate,
		OnlyHealthy:     in.OnlyHealthy,
		MaxLatencyMs:    in.MaxLatencyMs,
		NameTemplate:    in.NameTemplate,
		NodeScript:      in.NodeScript,
		ChainIDs:        chainIDs,
		Format:          in.Format,
		TokenHash:       tokenHash,
		TokenPrefix:     in.TokenPrefix,
		MaxNodes:        in.MaxNodes,
		MaxDevices:      in.MaxDevices,
		AllowPaid:       in.AllowPaid,
	}
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO shares
		 (id, tenant_id, name, expression, saved_query_id, template_id, format_templates, selection_mode,
		  selected_node_ids, exclude_regex, include_regex, deduplicate, only_healthy, chain_ids,
		  format, token_hash, token_prefix, expires_at, max_nodes, max_devices, allow_paid, max_latency_ms, name_template, node_script)
		 VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
		 RETURNING `+shareColumns,
		sh.ID, sh.TenantID, sh.Name, sh.Expression, savedQueryID, templateID, string(formatTemplatesJSON), sh.SelectionMode,
		sh.SelectedNodeIDs, sh.ExcludeRegex, sh.IncludeRegex, sh.Deduplicate, sh.OnlyHealthy, sh.ChainIDs,
		sh.Format, sh.TokenHash, sh.TokenPrefix, expiresAt, sh.MaxNodes, sh.MaxDevices, sh.AllowPaid, sh.MaxLatencyMs, sh.NameTemplate, sh.NodeScript)
	scanned, err := scanShareRow(row, &sh)
	if err != nil {
		return nil, fmt.Errorf("create share: %w", err)
	}
	return scanned, nil
}

func (r *ShareRepository) List(ctx context.Context, scope TenantScope) ([]Share, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+shareColumns+`
		 FROM shares WHERE tenant_id=$1
		 ORDER BY created_at DESC, id DESC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Share
	for rows.Next() {
		sh, err := scanShareRow(rows, &Share{})
		if err != nil {
			return nil, err
		}
		out = append(out, *sh)
	}
	return out, rows.Err()
}

func (r *ShareRepository) Get(ctx context.Context, scope TenantScope, id string) (*Share, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	shareID, err := parseUUID("share id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+shareColumns+`
		 FROM shares WHERE tenant_id=$1 AND id=$2`, scope.TenantID, shareID)
	sh, err := scanShareRow(row, &Share{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get share: %w", err)
	}
	return sh, nil
}

// Update applies a partial change to one tenant-owned share. It locks the row,
// merges the supplied fields with the stored values, re-validates the merged
// result and writes once. Unknown ids, cross-tenant ids and a missing saved
// query target all return ErrNotFound. Revoked shares are a state conflict.
func (r *ShareRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateShareInput) (*Share, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	shareID, err := parseUUID("share id", id)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin share update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`SELECT `+shareColumns+`
		 FROM shares WHERE tenant_id=$1 AND id=$2
		 FOR UPDATE`, scope.TenantID, shareID)
	current, err := scanShareRow(row, &Share{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load share for update: %w", err)
	}
	if current.RevokedAt != nil {
		return nil, ErrShareRevoked
	}

	next := *current
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
	}
	if in.Format != nil {
		next.Format = strings.TrimSpace(*in.Format)
	}
	if in.MaxNodes != nil {
		nodes := *in.MaxNodes
		if nodes == 0 {
			nodes = DefaultShareMaxNodes
		}
		if nodes < 1 || nodes > MaxShareNodes {
			return nil, fmt.Errorf("%w: max nodes must be 0 or between 1 and %d", ErrInvalidShare, MaxShareNodes)
		}
		next.MaxNodes = nodes
	}
	if in.MaxDevices != nil {
		devices := *in.MaxDevices
		if devices < 0 || devices > MaxShareDevices {
			return nil, fmt.Errorf("%w: max devices must be 0 (unlimited) or between 1 and %d", ErrInvalidShare, MaxShareDevices)
		}
		next.MaxDevices = devices
	}
	if in.AllowPaid != nil {
		next.AllowPaid = *in.AllowPaid
	}
	if in.TemplateID != nil {
		trimmed := strings.TrimSpace(*in.TemplateID)
		if trimmed == "" {
			next.TemplateID = ""
		} else {
			tid, err := parseUUID("template id", trimmed)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
			}
			next.TemplateID = tid
		}
	}
	if in.FormatTemplates != nil {
		ft, err := normalizeFormatTemplates(*in.FormatTemplates)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.FormatTemplates = ft
	}
	if in.SelectionMode != nil {
		m, err := normalizeSelectionMode(*in.SelectionMode)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.SelectionMode = m
	}
	if in.SelectedNodeIDs != nil {
		ids, err := normalizeUUIDList("selectedNodeIds", *in.SelectedNodeIDs, 5000)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.SelectedNodeIDs = ids
	}
	if in.ExcludeRegex != nil {
		ex, err := validateOptionalRegex("excludeRegex", *in.ExcludeRegex)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.ExcludeRegex = ex
	}
	if in.IncludeRegex != nil {
		inc, err := validateOptionalRegex("includeRegex", *in.IncludeRegex)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.IncludeRegex = inc
	}
	if in.Deduplicate != nil {
		next.Deduplicate = *in.Deduplicate
	}
	if in.OnlyHealthy != nil {
		next.OnlyHealthy = *in.OnlyHealthy
	}
	if in.NameTemplate != nil {
		next.NameTemplate = strings.TrimSpace(*in.NameTemplate)
	}
	if in.NodeScript != nil {
		if len(*in.NodeScript) > 64*1024 {
			return nil, fmt.Errorf("%w: nodeScript is too long", ErrInvalidShare)
		}
		next.NodeScript = strings.TrimSpace(*in.NodeScript)
	}
	if in.MaxLatencyMs != nil {
		if *in.MaxLatencyMs < 0 || *in.MaxLatencyMs > MaxShareLatencyMs {
			return nil, fmt.Errorf("%w: maxLatencyMs must be 0 (no cap) or between 1 and %d", ErrInvalidShare, MaxShareLatencyMs)
		}
		next.MaxLatencyMs = *in.MaxLatencyMs
	}
	if in.ChainIDs != nil {
		ids, err := normalizeUUIDList("chainIds", *in.ChainIDs, 100)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		next.ChainIDs = ids
	}

	hasSavedQuery := in.SavedQueryID != nil && strings.TrimSpace(*in.SavedQueryID) != ""
	hasExpression := in.Expression != nil && strings.TrimSpace(*in.Expression) != ""
	if hasSavedQuery && hasExpression {
		return nil, fmt.Errorf("%w: savedQueryId and expression are mutually exclusive", ErrInvalidShare)
	}

	var savedQueryID any
	if hasSavedQuery {
		id, err := parseUUID("saved query id", *in.SavedQueryID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		var expression string
		err = tx.QueryRow(ctx,
			`SELECT expression FROM saved_queries WHERE tenant_id=$1 AND id=$2`,
			scope.TenantID, id).Scan(&expression)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSavedQueryNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("load saved query for share: %w", err)
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
		}
		savedQueryID = parsed
		next.SavedQueryID = parsed.String()
		next.Expression = strings.TrimSpace(expression)
	} else if in.SavedQueryID != nil {
		next.SavedQueryID = ""
	}
	if in.Expression != nil && !hasSavedQuery {
		next.Expression = strings.TrimSpace(*in.Expression)
		if next.Expression != "" {
			next.SavedQueryID = ""
		}
	}

	now := time.Now().UTC()
	if in.ClearExpiresAt {
		next.ExpiresAt = nil
	} else if in.ExpiresAt != nil {
		expires := in.ExpiresAt.UTC()
		if !expires.After(now) || expires.After(now.Add(time.Duration(MaxShareExpiryDays)*24*time.Hour)) {
			return nil, fmt.Errorf("%w: expiresAt must be in the future and within %d days", ErrInvalidShare, MaxShareExpiryDays)
		}
		next.ExpiresAt = &expires
	}

	if next.Name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidShare)
	}
	if !ValidShareFormat(next.Format) {
		return nil, fmt.Errorf("%w: invalid format %q", ErrInvalidShare, next.Format)
	}
	next.Expression = strings.TrimSpace(next.Expression)
	if next.SelectionMode == "" {
		next.SelectionMode = ShareSelectionDynamic
	}
	switch next.SelectionMode {
	case ShareSelectionDynamic:
		if next.SavedQueryID == "" && next.Expression == "" {
			return nil, fmt.Errorf("%w: expression or saved query is required", ErrInvalidShare)
		}
	case ShareSelectionManual:
		if len(next.SelectedNodeIDs) == 0 && len(next.ChainIDs) == 0 {
			return nil, fmt.Errorf("%w: manual selection requires at least one node or chain", ErrInvalidShare)
		}
	case ShareSelectionHybrid:
		if next.Expression == "" && len(next.SelectedNodeIDs) == 0 && len(next.ChainIDs) == 0 {
			return nil, fmt.Errorf("%w: hybrid selection requires a query expression, nodes or chains", ErrInvalidShare)
		}
	}
	if next.SavedQueryID != "" && next.Expression == "" {
		return nil, fmt.Errorf("%w: saved query has an empty expression", ErrInvalidShare)
	}
	if next.Expression != "" {
		if _, _, err := query.Build(next.Expression, 2); err != nil {
			return nil, fmt.Errorf("%w: invalid query expression: %v", ErrInvalidShare, err)
		}
	}

	var expiresAt any
	if next.ExpiresAt != nil {
		expiresAt = next.ExpiresAt.UTC()
	}
	var templateIDParam any
	if next.TemplateID != "" {
		templateIDParam = next.TemplateID
	}
	if next.SelectedNodeIDs == nil {
		next.SelectedNodeIDs = []string{}
	}
	if next.ChainIDs == nil {
		next.ChainIDs = []string{}
	}
	if next.FormatTemplates == nil {
		next.FormatTemplates = map[string]string{}
	}
	formatTemplatesJSON, err := json.Marshal(next.FormatTemplates)
	if err != nil {
		return nil, fmt.Errorf("marshal formatTemplates: %w", err)
	}
	row = tx.QueryRow(ctx,
		`UPDATE shares
		 SET name=$3, expression=$4, saved_query_id=$5, template_id=$6, format_templates=$7::jsonb, selection_mode=$8,
		     selected_node_ids=$9, exclude_regex=$10, include_regex=$11, deduplicate=$12,
		     only_healthy=$13, chain_ids=$14, format=$15,
		     expires_at=$16, max_nodes=$17, max_devices=$18, allow_paid=$19, max_latency_ms=$20, name_template=$21, node_script=$22, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+shareColumns,
		scope.TenantID, shareID, next.Name, next.Expression, savedQueryID, templateIDParam, string(formatTemplatesJSON), next.SelectionMode,
		next.SelectedNodeIDs, next.ExcludeRegex, next.IncludeRegex, next.Deduplicate,
		next.OnlyHealthy, next.ChainIDs, next.Format, expiresAt, next.MaxNodes, next.MaxDevices, next.AllowPaid, next.MaxLatencyMs, next.NameTemplate, next.NodeScript)
	updated, err := scanShareRow(row, &Share{})
	if err != nil {
		return nil, fmt.Errorf("update share: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit share update: %w", err)
	}
	return updated, nil
}

// RotateToken replaces only the token digest and display prefix. The caller
// supplies a token created by the share package; no plaintext token reaches
// the store. The old digest stops resolving as soon as this transaction commits.
func (r *ShareRepository) RotateToken(ctx context.Context, scope TenantScope, id, tokenHash, tokenPrefix string) (*Share, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	shareID, err := parseUUID("share id", id)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidShare, err)
	}
	tokenHash = strings.ToLower(strings.TrimSpace(tokenHash))
	if !ValidTokenHash(tokenHash) {
		return nil, fmt.Errorf("%w: token hash must be 64 lowercase hex characters", ErrInvalidShare)
	}
	tokenPrefix = strings.TrimSpace(tokenPrefix)
	if tokenPrefix == "" || len(tokenPrefix) > 8 {
		return nil, fmt.Errorf("%w: invalid token prefix", ErrInvalidShare)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin share token rotation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	row := tx.QueryRow(ctx,
		`SELECT `+shareColumns+`
		 FROM shares WHERE tenant_id=$1 AND id=$2
		 FOR UPDATE`, scope.TenantID, shareID)
	current, err := scanShareRow(row, &Share{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load share for token rotation: %w", err)
	}
	if current.RevokedAt != nil {
		return nil, fmt.Errorf("%w: %s", ErrShareRevoked, current.ID)
	}
	if current.ExpiresAt != nil && !current.ExpiresAt.After(time.Now().UTC()) {
		return nil, fmt.Errorf("%w: %s", ErrShareExpired, current.ID)
	}

	row = tx.QueryRow(ctx,
		`UPDATE shares
		 SET token_hash=$3, token_prefix=$4, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+shareColumns,
		scope.TenantID, shareID, tokenHash, tokenPrefix)
	rotated, err := scanShareRow(row, &Share{})
	if err != nil {
		return nil, fmt.Errorf("rotate share token: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit share token rotation: %w", err)
	}
	return rotated, nil
}

func (r *ShareRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	shareID, err := parseUUID("share id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM shares WHERE tenant_id=$1 AND id=$2`, scope.TenantID, shareID)
	if err != nil {
		return fmt.Errorf("delete share: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Revoke marks a share unusable without deleting its access history. Revoking
// an already-revoked share is idempotent.
func (r *ShareRepository) Revoke(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	shareID, err := parseUUID("share id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE shares
		 SET revoked_at = COALESCE(revoked_at, now()), updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, shareID)
	if err != nil {
		return fmt.Errorf("revoke share: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveToken is the one intentionally unscoped read: the token is the
// capability that selects the tenant. Callers must use the returned TenantID
// for every subsequent query and must never trust a tenant header for public
// share requests.
//
// The lookup compares SHA-256 digests. Tokens have 256 bits of entropy, so the
// B-tree probe on the hash cannot be used as a meaningful timing oracle for the
// token itself. Revoked and expired shares collapse to ErrNotFound so callers
// cannot distinguish the reason.
func (r *ShareRepository) ResolveToken(ctx context.Context, tokenHash string) (*Share, error) {
	tokenHash = strings.ToLower(strings.TrimSpace(tokenHash))
	if !ValidTokenHash(tokenHash) {
		return nil, ErrNotFound
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+shareColumns+`
		 FROM shares
		 WHERE token_hash=$1
		   AND revoked_at IS NULL
		   AND (expires_at IS NULL OR expires_at > now())`, tokenHash)
	sh, err := scanShareRow(row, &Share{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("resolve share token: %w", err)
	}
	return sh, nil
}

// ShareNodes returns canonical node columns for a share expression. Three
// invariants are enforced in SQL, not by the expression: visibility must be
// 'public', flag:blocked nodes are excluded, and sources with category
// paid_subscription or unclassified are excluded unless allowPaid is true. An
// expression that asks for vis:private can therefore only match the empty set.
func (r *ShareRepository) ShareNodes(ctx context.Context, scope TenantScope, expression string, maxNodes int, allowPaid bool) ([]ProbeNode, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if maxNodes == 0 {
		maxNodes = DefaultShareMaxNodes
	}
	if maxNodes < 1 || maxNodes > MaxShareNodes {
		return nil, fmt.Errorf("share max nodes must be between 1 and %d", MaxShareNodes)
	}
	where, qArgs, err := query.Build(expression, 2)
	if err != nil {
		return nil, fmt.Errorf("invalid share query expression: %w", err)
	}
	args := []any{scope.TenantID}
	args = append(args, qArgs...)
	allowPaidParam := len(args) + 1
	args = append(args, allowPaid)
	limitParam := len(args) + 1
	args = append(args, maxNodes)

	sql := `SELECT id::text, protocol, server, port,
	               transport::text, security::text, mux::text, extra::text,
	               COALESCE(
	                 NULLIF(BTRIM(n.alias), ''),
	                 NULLIF(BTRIM(n.note), ''),
	                 (SELECT NULLIF(BTRIM(s.name_in_source), '')
	                  FROM sightings s
	                  WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active
	                  ORDER BY s.last_seen_at DESC
	                  LIMIT 1),
	                 n.display_name
	               ) AS friendly_name,
	               visibility, trust_class, tier,
	               COALESCE(n.tag_keys, '{}'::text[]), COALESCE(n.metric_country, ''), COALESCE(n.dialer_proxy_node_id::text, ''), n.metric_latency_ms, n.metric_fraud_score, n.metric_unlock_granted, n.metric_unlock_total
	        FROM nodes n
	        WHERE n.tenant_id = $1
	          AND n.visibility = 'public'
	          AND NOT ('flag:blocked' = ANY(n.tag_keys))
	          AND ($` + fmt.Sprint(allowPaidParam) + `::boolean OR n.source_category NOT IN ('paid_subscription', 'unclassified'))
	          AND (` + where + `)
	        ORDER BY n.display_name ASC, n.id ASC
	        LIMIT $` + fmt.Sprint(limitParam)
	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("share nodes: %w", err)
	}
	defer rows.Close()

	return scanProbeNodes(rows)
}

// ShareNodesForShare resolves the concrete node set for a share across
// manual, dynamic, and hybrid selection modes while enforcing visibility,
// paid-source guardrails, blocklist exclusion, and optional health filtering.
func (r *ShareRepository) ShareNodesForShare(ctx context.Context, scope TenantScope, sh *Share) ([]ProbeNode, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if sh == nil {
		return nil, fmt.Errorf("nil share")
	}
	maxNodes := sh.MaxNodes
	if maxNodes == 0 {
		maxNodes = DefaultShareMaxNodes
	}
	if maxNodes < 1 || maxNodes > MaxShareNodes {
		return nil, fmt.Errorf("share max nodes must be between 1 and %d", MaxShareNodes)
	}
	mode := sh.SelectionMode
	if mode == "" {
		mode = ShareSelectionDynamic
	}

	args := []any{scope.TenantID}
	clauses := make([]string, 0, 2)

	if (mode == ShareSelectionManual || mode == ShareSelectionHybrid) && len(sh.SelectedNodeIDs) > 0 {
		param := len(args) + 1
		args = append(args, sh.SelectedNodeIDs)
		clauses = append(clauses, fmt.Sprintf("n.id = ANY($%d::uuid[])", param))
	}
	if (mode == ShareSelectionDynamic || mode == ShareSelectionHybrid) && strings.TrimSpace(sh.Expression) != "" {
		where, qArgs, err := query.Build(sh.Expression, len(args)+1)
		if err != nil {
			return nil, fmt.Errorf("invalid share query expression: %w", err)
		}
		args = append(args, qArgs...)
		clauses = append(clauses, "("+where+")")
	}
	if len(clauses) == 0 {
		return []ProbeNode{}, nil
	}

	allowPaidParam := len(args) + 1
	args = append(args, sh.AllowPaid)
	onlyHealthyParam := len(args) + 1
	args = append(args, sh.OnlyHealthy)
	maxLatencyParam := len(args) + 1
	args = append(args, sh.MaxLatencyMs)
	limitParam := len(args) + 1
	args = append(args, maxNodes)

	sql := `SELECT id::text, protocol, server, port,
	               transport::text, security::text, mux::text, extra::text,
	               COALESCE(
	                 NULLIF(BTRIM(n.alias), ''),
	                 NULLIF(BTRIM(n.note), ''),
	                 (SELECT NULLIF(BTRIM(s.name_in_source), '')
	                  FROM sightings s
	                  WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active
	                  ORDER BY s.last_seen_at DESC
	                  LIMIT 1),
	                 n.display_name
	               ) AS friendly_name,
	               visibility, trust_class, tier,
	               COALESCE(n.tag_keys, '{}'::text[]), COALESCE(n.metric_country, ''), COALESCE(n.dialer_proxy_node_id::text, ''), n.metric_latency_ms, n.metric_fraud_score, n.metric_unlock_granted, n.metric_unlock_total
	        FROM nodes n
	        WHERE n.tenant_id = $1
	          AND n.visibility = 'public'
	          AND NOT ('flag:blocked' = ANY(n.tag_keys))
	          AND ($` + fmt.Sprint(allowPaidParam) + `::boolean OR n.source_category NOT IN ('paid_subscription', 'unclassified'))
	          AND (NOT $` + fmt.Sprint(onlyHealthyParam) + `::boolean OR n.last_probe_ok IS TRUE)
	          AND ($` + fmt.Sprint(maxLatencyParam) + `::int = 0 OR (n.metric_latency_ms IS NOT NULL AND n.metric_latency_ms <= $` + fmt.Sprint(maxLatencyParam) + `::int))
	          AND (` + strings.Join(clauses, " OR ") + `)
	        ORDER BY n.display_name ASC, n.id ASC
	        LIMIT $` + fmt.Sprint(limitParam)

	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("share nodes for share: %w", err)
	}
	defer rows.Close()

	return scanProbeNodes(rows)
}

// CountDistinctDevices returns the number of distinct derived device hashes
// that successfully fetched one share during the trailing 24 hours. 200 and
// 304 both count; rejected/errored requests and rows with a NULL hash do not.
// The query is always tenant-scoped. An optional candidate hash (the current
// request) is included in the union so the N+1-th distinct device is rejected
// before rendering; repeat requests from an already-counted device still pass.
func (r *ShareRepository) CountDistinctDevices(ctx context.Context, scope TenantScope, shareID string, window time.Duration, candidate ...string) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	id, err := parseUUID("share id", shareID)
	if err != nil {
		return 0, err
	}
	if window <= 0 {
		window = DeviceLimitWindow
	}
	var candidateHash any
	for _, value := range candidate {
		if value = strings.TrimSpace(value); value != "" {
			candidateHash = value
			break
		}
	}
	var count int
	err = r.store.pool.QueryRow(ctx,
		`SELECT COUNT(DISTINCT hash)::int FROM (
		   SELECT remote_hash AS hash FROM share_access_logs
		   WHERE tenant_id=$1 AND share_id=$2
		     AND accessed_at > now() - $3::interval
		     AND status IN (200, 304)
		     AND remote_hash IS NOT NULL
		   UNION ALL
		   SELECT $4::text WHERE $4::text IS NOT NULL
		 ) observed`,
		scope.TenantID, id, window, candidateHash).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count distinct share devices: %w", err)
	}
	return count, nil
}

// CountDistinctDevicesByShare computes the same 24h distinct-device count as
// CountDistinctDevices for many shares in one query. The share list uses it to
// avoid one access-log scan per row.
func (r *ShareRepository) CountDistinctDevicesByShare(ctx context.Context, scope TenantScope, shareIDs []string, window time.Duration) (map[string]int, error) {
	out := make(map[string]int, len(shareIDs))
	if err := scope.Validate(); err != nil {
		return out, err
	}
	if len(shareIDs) == 0 {
		return out, nil
	}
	if window <= 0 {
		window = DeviceLimitWindow
	}
	ids := make([]string, 0, len(shareIDs))
	for _, raw := range shareIDs {
		id, err := parseUUID("share id", raw)
		if err != nil {
			return out, err
		}
		ids = append(ids, id)
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT share_id::text, COUNT(DISTINCT remote_hash)::int
		   FROM share_access_logs
		  WHERE tenant_id=$1 AND share_id = ANY($2::uuid[])
		    AND accessed_at > now() - $3::interval
		    AND status IN (200, 304)
		    AND remote_hash IS NOT NULL
		  GROUP BY share_id`,
		scope.TenantID, ids, window)
	if err != nil {
		return out, fmt.Errorf("count distinct share devices by share: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var shareID string
		var count int
		if err := rows.Scan(&shareID, &count); err != nil {
			return out, fmt.Errorf("scan share device count: %w", err)
		}
		out[shareID] = count
	}
	return out, rows.Err()
}

// ShareDeviceAtLimit is the pure decision helper for the public endpoint:
// unlimited shares never block, and access is denied only after the number of
// distinct successful devices exceeds the configured cap.
func ShareDeviceAtLimit(distinct, maxDevices int) bool {
	return model.ShareDeviceAtLimit(distinct, maxDevices)
}

// RecordAccess updates the share counters and appends one access-log row in a
// single transaction. It returns ErrNotFound if the share disappeared between
// resolution and logging; the caller may ignore that for the response.
func (r *ShareRepository) RecordAccess(ctx context.Context, scope TenantScope, shareID string, a ShareAccess) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	id, err := parseUUID("share id", shareID)
	if err != nil {
		return err
	}
	accessedAt := a.AccessedAt
	if accessedAt.IsZero() {
		accessedAt = time.Now().UTC()
	} else {
		accessedAt = accessedAt.UTC()
	}
	var remoteHash any
	if strings.TrimSpace(a.RemoteHash) != "" {
		remoteHash = strings.TrimSpace(a.RemoteHash)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`UPDATE shares
		 SET last_accessed_at = $3, access_count = access_count + 1, updated_at = now()
		 WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id, accessedAt)
	if err != nil {
		return fmt.Errorf("record share access: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	nodeNamesJSON, err := json.Marshal(a.NodeNames)
	if err != nil || len(a.NodeNames) == 0 {
		nodeNamesJSON = []byte("[]")
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO share_access_logs
		 (tenant_id, share_id, accessed_at, remote_hash, status, node_count, bytes, client_kind, doc_etag, format, node_names)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		scope.TenantID, id, accessedAt, remoteHash, a.Status, a.NodeCount, a.Bytes,
		strings.TrimSpace(a.ClientKind), strings.TrimSpace(a.DocETag), strings.TrimSpace(a.Format), nodeNamesJSON); err != nil {
		return fmt.Errorf("record share access log: %w", err)
	}
	return tx.Commit(ctx)
}

// ListAccesses returns recent access-log rows for one tenant-scoped share.
// The remote hash is a derived client fingerprint; raw IP addresses are never
// stored or returned.
func (r *ShareRepository) ListAccesses(ctx context.Context, scope TenantScope, shareID string, limit int) ([]ShareAccess, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	id, err := parseUUID("share id", shareID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id, accessed_at, COALESCE(remote_hash,''), status,
		        COALESCE(node_count,0), COALESCE(bytes,0),
		        COALESCE(client_kind,''), COALESCE(doc_etag,''), COALESCE(format,''),
		        COALESCE(node_names, '[]'::jsonb)
		 FROM share_access_logs
		 WHERE tenant_id=$1 AND share_id=$2
		 ORDER BY accessed_at DESC, id DESC
		 LIMIT $3`, scope.TenantID, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShareAccess
	for rows.Next() {
		var a ShareAccess
		var rawNames []byte
		if err := rows.Scan(&a.ID, &a.AccessedAt, &a.RemoteHash, &a.Status, &a.NodeCount, &a.Bytes,
			&a.ClientKind, &a.DocETag, &a.Format, &rawNames); err != nil {
			return nil, err
		}
		if len(rawNames) > 0 {
			_ = json.Unmarshal(rawNames, &a.NodeNames)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

const shareColumns = `id::text, tenant_id::text, name, expression,
	COALESCE(saved_query_id::text, ''), COALESCE(template_id::text, ''),
	COALESCE(format_templates::text, '{}'),
	selection_mode, COALESCE(selected_node_ids::text[], '{}'),
	exclude_regex, include_regex, deduplicate, only_healthy,
	COALESCE(chain_ids::text[], '{}'),
	format, token_hash, token_prefix,
	expires_at, revoked_at, last_accessed_at, access_count, max_nodes, max_devices,
	allow_paid, max_latency_ms, name_template, node_script, created_at, updated_at`

type shareScanner interface {
	Scan(dest ...any) error
}

func scanShareRow(row shareScanner, sh *Share) (*Share, error) {
	var expiresAt, revokedAt, lastAccessedAt pgtype.Timestamptz
	var formatTemplatesJSON string
	if err := row.Scan(&sh.ID, &sh.TenantID, &sh.Name, &sh.Expression,
		&sh.SavedQueryID, &sh.TemplateID,
		&formatTemplatesJSON,
		&sh.SelectionMode, &sh.SelectedNodeIDs,
		&sh.ExcludeRegex, &sh.IncludeRegex, &sh.Deduplicate, &sh.OnlyHealthy,
		&sh.ChainIDs,
		&sh.Format, &sh.TokenHash, &sh.TokenPrefix,
		&expiresAt, &revokedAt, &lastAccessedAt, &sh.AccessCount, &sh.MaxNodes, &sh.MaxDevices,
		&sh.AllowPaid, &sh.MaxLatencyMs, &sh.NameTemplate, &sh.NodeScript, &sh.CreatedAt, &sh.UpdatedAt); err != nil {
		return nil, err
	}
	if strings.TrimSpace(formatTemplatesJSON) != "" {
		if err := json.Unmarshal([]byte(formatTemplatesJSON), &sh.FormatTemplates); err != nil {
			return nil, fmt.Errorf("decode format_templates: %w", err)
		}
	}
	if sh.FormatTemplates == nil {
		sh.FormatTemplates = map[string]string{}
	}
	if sh.SelectedNodeIDs == nil {
		sh.SelectedNodeIDs = []string{}
	}
	if sh.ChainIDs == nil {
		sh.ChainIDs = []string{}
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		sh.ExpiresAt = &t
	}
	if revokedAt.Valid {
		t := revokedAt.Time
		sh.RevokedAt = &t
	}
	if lastAccessedAt.Valid {
		t := lastAccessedAt.Time
		sh.LastAccessedAt = &t
	}
	return sh, nil
}

// ValidShareFormat reports whether format is a supported export.
func ValidShareFormat(format string) bool { return model.ValidShareFormat(format) }

// ValidConcreteShareFormat reports whether format names an explicit export.
func ValidConcreteShareFormat(format string) bool { return model.ValidConcreteShareFormat(format) }

// ValidTokenHash reports whether value is a lowercase hex SHA-256 digest.
func ValidTokenHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	if value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
