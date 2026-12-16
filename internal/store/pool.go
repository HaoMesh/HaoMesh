package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"nodehub/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"nodehub/internal/query"
	"nodehub/internal/secret"
)

const (
	PoolStrategySelect      = model.PoolStrategySelect
	PoolStrategyURLTest     = model.PoolStrategyURLTest
	PoolStrategyFallback    = model.PoolStrategyFallback
	PoolStrategyLoadBalance = model.PoolStrategyLoadBalance

	// DefaultPoolMaxNodes bounds a rendered pool. The DB CHECK accepts
	// 1..20000; the API defaults to 5000.
	DefaultPoolMaxNodes = model.DefaultPoolMaxNodes
	MaxPoolNodes        = model.MaxPoolNodes

	DefaultPoolListenAddr = model.DefaultPoolListenAddr
	DefaultPoolMinTrust   = model.DefaultPoolMinTrust
	maxPoolNameLen        = 128

	// MaxPoolDailyQuotaBytes caps a pool's per-user daily quota at 1 PiB. Zero
	// means unlimited.
	MaxPoolDailyQuotaBytes int64 = model.MaxPoolDailyQuotaBytes
	// MaxPoolRateLimitBPS caps a pool's per-user rate limit at 10 Gbps. Zero
	// means unlimited.
	MaxPoolRateLimitBPS int64 = model.MaxPoolRateLimitBPS
)

// ErrPoolPortInUse means another pool in the same tenant already listens on
// the requested port. The database constraint is the authority.
var (
	ErrPoolPortInUse         = model.ErrPoolPortInUse
	ErrInvalidPoolQuery      = model.ErrInvalidPoolQuery
	ErrInvalidPoolListenAddr = model.ErrInvalidPoolListenAddr
	ErrInvalidPoolListenPort = model.ErrInvalidPoolListenPort
	// ErrPoolSecretNotConfigured means a custom pool password was supplied or
	// read without a configured NODE_SECRET_KEY box.
	ErrPoolSecretNotConfigured = errors.New("pool secret key is not configured")
)

// Pool is a dynamic proxy pool: members are recomputed from Expression (or an
// empty expression meaning all eligible nodes) on every render, constrained by
// MinTrustClass and MaxNodes. Node configuration is never copied.
// Pool is the neutral delivery/runtime DTO (see internal/model).
type Pool = model.Pool

// CreatePoolInput/UpdatePoolSettingsInput are neutral DTOs (see internal/model).
type CreatePoolInput = model.CreatePoolInput
type UpdatePoolSettingsInput = model.UpdatePoolSettingsInput

type PoolRepository struct {
	store *Store
}

func NewPoolRepository(s *Store) *PoolRepository {
	return &PoolRepository{store: s}
}

func (r *PoolRepository) Create(ctx context.Context, scope TenantScope, in CreatePoolInput) (*Pool, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if err := ValidatePoolName(name); err != nil {
		return nil, err
	}
	if !ValidPoolStrategy(in.Strategy) {
		return nil, fmt.Errorf("invalid pool strategy %q (want select, url-test, fallback or load-balance)", in.Strategy)
	}
	lbStrategy := strings.TrimSpace(in.LBStrategy)
	if !model.ValidPoolLBStrategy(lbStrategy) {
		return nil, fmt.Errorf("invalid pool lb strategy %q (want consistent-hashing, round-robin or sticky-sessions)", lbStrategy)
	}
	trust := strings.TrimSpace(in.MinTrustClass)
	if trust == "" {
		trust = DefaultPoolMinTrust
	}
	if !ValidPoolTrustClass(trust) {
		return nil, fmt.Errorf("invalid pool min trust class %q (want T0..T4)", trust)
	}
	maxNodes := in.MaxNodes
	if maxNodes == 0 {
		maxNodes = DefaultPoolMaxNodes
	}
	if maxNodes < 1 || maxNodes > MaxPoolNodes {
		return nil, fmt.Errorf("pool max nodes must be between 1 and %d", MaxPoolNodes)
	}
	addr := strings.TrimSpace(in.ListenAddr)
	if addr == "" {
		addr = DefaultPoolListenAddr
	}
	if err := ValidatePoolListenAddr(addr); err != nil {
		return nil, err
	}
	if in.ListenPort < 1 || in.ListenPort > 65535 {
		return nil, fmt.Errorf("pool listen port must be between 1 and 65535")
	}
	if in.DailyQuotaBytes < 0 || in.DailyQuotaBytes > MaxPoolDailyQuotaBytes {
		return nil, fmt.Errorf("pool daily quota must be between 0 and %d bytes", MaxPoolDailyQuotaBytes)
	}
	if in.RateLimitBPS < 0 || in.RateLimitBPS > MaxPoolRateLimitBPS {
		return nil, fmt.Errorf("pool rate limit must be between 0 and %d bps", MaxPoolRateLimitBPS)
	}

	expression := strings.TrimSpace(in.Expression)
	if expression != "" {
		if _, _, err := query.Build(expression, 2); err != nil {
			return nil, fmt.Errorf("invalid pool query expression: %w", err)
		}
	}
	var savedQueryID any
	if strings.TrimSpace(in.SavedQueryID) != "" {
		saved, err := NewSavedQueryRepository(r.store).Get(ctx, scope, strings.TrimSpace(in.SavedQueryID))
		if err != nil {
			return nil, err
		}
		savedQueryID = saved.ID
		in.SavedQueryID = saved.ID
		if expression == "" {
			expression = saved.Expression
		}
	}

	var routeRuleSetID any
	if rid := strings.TrimSpace(in.RouteRuleSetID); rid != "" {
		if _, err := NewRouteRuleRepository(r.store).GetRuleSet(ctx, scope, rid); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, fmt.Errorf("%w: route rule set not found", ErrNotFound)
			}
			return nil, err
		}
		routeRuleSetID = rid
		in.RouteRuleSetID = rid
	}

	p := Pool{
		ID:              uuid.NewString(),
		TenantID:        canonicalUUID(scope.TenantID),
		Name:            name,
		Expression:      expression,
		SavedQueryID:    in.SavedQueryID,
		Strategy:        in.Strategy,
		LBStrategy:      lbStrategy,
		RouteRuleSetID:  in.RouteRuleSetID,
		MinTrustClass:   trust,
		MaxNodes:        maxNodes,
		ListenAddr:      addr,
		ListenPort:      in.ListenPort,
		Enabled:         in.Enabled,
		DailyQuotaBytes: in.DailyQuotaBytes,
		RateLimitBPS:    in.RateLimitBPS,
		Username:        strings.TrimSpace(in.Username),
	}
	passwordPlaintext := strings.TrimSpace(in.Password)
	var (
		passwordCiphertext []byte
		passwordNonce      []byte
		passwordKeyVersion any
	)
	if passwordPlaintext != "" {
		box := r.store.secretBoxOrNil()
		if box == nil {
			return nil, ErrPoolSecretNotConfigured
		}
		ct, nonce, version, err := box.Seal([]byte(passwordPlaintext),
			secret.PoolPasswordAssociatedData(p.TenantID, p.ID))
		if err != nil {
			return nil, fmt.Errorf("seal pool password: %w", err)
		}
		passwordCiphertext, passwordNonce, passwordKeyVersion = ct, nonce, version
		p.Password = passwordPlaintext
		p.HasCustomPassword = true
	}
	row := r.store.pool.QueryRow(ctx,
		`INSERT INTO pools
		 (id, tenant_id, name, expression, saved_query_id, strategy, lb_strategy, route_rule_set_id,
		  min_trust_class, max_nodes, listen_addr, listen_port, enabled,
		  daily_quota_bytes, rate_limit_bps, username, password,
		  password_ciphertext, password_nonce, password_key_version)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		 RETURNING `+poolColumns,
		p.ID, p.TenantID, p.Name, p.Expression, savedQueryID, p.Strategy, p.LBStrategy, routeRuleSetID,
		p.MinTrustClass, p.MaxNodes, p.ListenAddr, p.ListenPort, p.Enabled,
		p.DailyQuotaBytes, p.RateLimitBPS, p.Username, "",
		passwordCiphertext, passwordNonce, passwordKeyVersion)
	scanned, err := r.scanPoolRow(row, &p)
	if err != nil {
		if isPoolPortUniqueViolation(err) {
			return nil, ErrPoolPortInUse
		}
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return scanned, nil
}

func (r *PoolRepository) List(ctx context.Context, scope TenantScope) ([]Pool, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+poolColumns+`
		 FROM pools WHERE tenant_id=$1
		 ORDER BY created_at DESC, id DESC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Pool
	for rows.Next() {
		p, err := r.scanPoolRow(rows, &Pool{})
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *PoolRepository) Get(ctx context.Context, scope TenantScope, id string) (*Pool, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	poolID, err := parseUUID("pool id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+poolColumns+`
		 FROM pools WHERE tenant_id=$1 AND id=$2`, scope.TenantID, poolID)
	p, err := r.scanPoolRow(row, &Pool{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get pool: %w", err)
	}
	return p, nil
}

// UpdatePoolSettingsInput changes editable pool settings, including query
// selector and listener binding. Nil fields keep their current value.
func (r *PoolRepository) UpdateSettings(ctx context.Context, scope TenantScope, id string, in UpdatePoolSettingsInput) (*Pool, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	poolID, err := parseUUID("pool id", id)
	if err != nil {
		return nil, err
	}
	var name any
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if err := ValidatePoolName(trimmed); err != nil {
			return nil, err
		}
		name = trimmed
	}
	if in.Strategy != nil && !ValidPoolStrategy(*in.Strategy) {
		return nil, fmt.Errorf("invalid pool strategy %q (want select, url-test, fallback or load-balance)", *in.Strategy)
	}
	lbStrategy := in.LBStrategy
	if lbStrategy != nil {
		trimmed := strings.TrimSpace(*lbStrategy)
		if !model.ValidPoolLBStrategy(trimmed) {
			return nil, fmt.Errorf("invalid pool lb strategy %q (want consistent-hashing, round-robin or sticky-sessions)", trimmed)
		}
		lbStrategy = &trimmed
	}
	var (
		setRouteRuleSet bool
		routeRuleSetVal any
	)
	if in.RouteRuleSetID != nil {
		setRouteRuleSet = true
		if rid := strings.TrimSpace(*in.RouteRuleSetID); rid != "" {
			if _, err := NewRouteRuleRepository(r.store).GetRuleSet(ctx, scope, rid); err != nil {
				if errors.Is(err, ErrNotFound) {
					return nil, fmt.Errorf("%w: route rule set not found", ErrNotFound)
				}
				return nil, err
			}
			routeRuleSetVal = rid
		}
	}
	if in.MinTrustClass != nil && !ValidPoolTrustClass(strings.TrimSpace(*in.MinTrustClass)) {
		return nil, fmt.Errorf("invalid pool min trust class %q (want T0..T4)", *in.MinTrustClass)
	}
	if in.MaxNodes != nil && (*in.MaxNodes < 1 || *in.MaxNodes > MaxPoolNodes) {
		return nil, fmt.Errorf("pool max nodes must be between 1 and %d", MaxPoolNodes)
	}
	var trust any
	if in.MinTrustClass != nil {
		trust = strings.TrimSpace(*in.MinTrustClass)
	}
	var listenAddr any
	if in.ListenAddr != nil {
		trimmed := strings.TrimSpace(*in.ListenAddr)
		if err := ValidatePoolListenAddr(trimmed); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidPoolListenAddr, err)
		}
		listenAddr = trimmed
	}
	if in.ListenPort != nil && (*in.ListenPort < 1 || *in.ListenPort > 65535) {
		return nil, fmt.Errorf("%w: listenPort must be between 1 and 65535", ErrInvalidPoolListenPort)
	}

	hasExpr := in.Expression != nil && strings.TrimSpace(*in.Expression) != ""
	hasSavedQuery := in.SavedQueryID != nil && strings.TrimSpace(*in.SavedQueryID) != ""
	if hasExpr && hasSavedQuery {
		return nil, fmt.Errorf("%w: provide at most one of expression or savedQueryId; omit both to match all eligible nodes", ErrInvalidPoolQuery)
	}

	var (
		setExpr       bool
		exprVal       string
		setSavedQuery bool
		savedQueryVal any
	)
	if hasSavedQuery {
		sid := strings.TrimSpace(*in.SavedQueryID)
		if _, err := parseUUID("saved query id", sid); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidPoolQuery, err)
		}
		saved, err := NewSavedQueryRepository(r.store).Get(ctx, scope, sid)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, ErrSavedQueryNotFound
			}
			return nil, err
		}
		if saved.Expression != "" {
			if _, _, err := query.Build(saved.Expression, 2); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidPoolQuery, err)
			}
		}
		setExpr = true
		exprVal = saved.Expression
		setSavedQuery = true
		savedQueryVal = saved.ID
	} else if in.Expression != nil {
		trimmedExpr := strings.TrimSpace(*in.Expression)
		if trimmedExpr != "" {
			if _, _, err := query.Build(trimmedExpr, 2); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidPoolQuery, err)
			}
		}
		setExpr = true
		exprVal = trimmedExpr
		setSavedQuery = true
		savedQueryVal = nil
	} else if in.SavedQueryID != nil {
		// Explicitly passing empty savedQueryId detaches the link while preserving expression.
		setSavedQuery = true
		savedQueryVal = nil
	}

	var username any
	if in.Username != nil {
		username = strings.TrimSpace(*in.Username)
	}
	var (
		setPassword        bool
		passwordCiphertext any
		passwordNonce      any
		passwordKeyVersion any
	)
	if in.Password != nil {
		setPassword = true
		if plaintext := strings.TrimSpace(*in.Password); plaintext != "" {
			box := r.store.secretBoxOrNil()
			if box == nil {
				return nil, ErrPoolSecretNotConfigured
			}
			ct, nonce, version, err := box.Seal([]byte(plaintext),
				secret.PoolPasswordAssociatedData(canonicalUUID(scope.TenantID), poolID))
			if err != nil {
				return nil, fmt.Errorf("seal pool password: %w", err)
			}
			passwordCiphertext, passwordNonce, passwordKeyVersion = ct, nonce, version
		}
	}

	row := r.store.pool.QueryRow(ctx,
		`UPDATE pools SET
		   name = COALESCE($3, name),
		   strategy = COALESCE($4, strategy),
		   min_trust_class = COALESCE($5, min_trust_class),
		   max_nodes = COALESCE($6, max_nodes),
		   enabled = COALESCE($7, enabled),
		   expression = CASE WHEN $8 THEN $9 ELSE expression END,
		   saved_query_id = CASE WHEN $10 THEN $11::uuid ELSE saved_query_id END,
		   listen_addr = COALESCE($12, listen_addr),
		   listen_port = COALESCE($13, listen_port),
		   username = COALESCE($14, username),
		   password = CASE WHEN $15 THEN '' ELSE password END,
		   password_ciphertext = CASE WHEN $15 THEN $16 ELSE password_ciphertext END,
		   password_nonce = CASE WHEN $15 THEN $17 ELSE password_nonce END,
		   password_key_version = CASE WHEN $15 THEN $18 ELSE password_key_version END,
		   lb_strategy = COALESCE($19, lb_strategy),
		   route_rule_set_id = CASE WHEN $20 THEN $21::uuid ELSE route_rule_set_id END,
		   updated_at = now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+poolColumns,
		scope.TenantID, poolID, name, in.Strategy, trust, in.MaxNodes, in.Enabled,
		setExpr, exprVal, setSavedQuery, savedQueryVal, listenAddr, in.ListenPort,
		username, setPassword, passwordCiphertext, passwordNonce, passwordKeyVersion,
		lbStrategy, setRouteRuleSet, routeRuleSetVal)
	p, err := r.scanPoolRow(row, &Pool{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		if isPoolPortUniqueViolation(err) {
			return nil, ErrPoolPortInUse
		}
		return nil, fmt.Errorf("update pool settings: %w", err)
	}
	return p, nil
}

// UpdateLimits changes a pool's daily quota and rate limit without touching
// its membership or listener. Tenant-scoped; both values are required (0 means
// unlimited) so a PATCH cannot accidentally clear a limit.
func (r *PoolRepository) UpdateLimits(ctx context.Context, scope TenantScope, id string, dailyQuotaBytes, rateLimitBPS int64) (*Pool, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	poolID, err := parseUUID("pool id", id)
	if err != nil {
		return nil, err
	}
	if dailyQuotaBytes < 0 || dailyQuotaBytes > MaxPoolDailyQuotaBytes {
		return nil, fmt.Errorf("pool daily quota must be between 0 and %d bytes", MaxPoolDailyQuotaBytes)
	}
	if rateLimitBPS < 0 || rateLimitBPS > MaxPoolRateLimitBPS {
		return nil, fmt.Errorf("pool rate limit must be between 0 and %d bps", MaxPoolRateLimitBPS)
	}
	row := r.store.pool.QueryRow(ctx,
		`UPDATE pools SET daily_quota_bytes=$3, rate_limit_bps=$4, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING `+poolColumns,
		scope.TenantID, poolID, dailyQuotaBytes, rateLimitBPS)
	p, err := r.scanPoolRow(row, &Pool{})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update pool limits: %w", err)
	}
	return p, nil
}

func (r *PoolRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	poolID, err := parseUUID("pool id", id)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM pools WHERE tenant_id=$1 AND id=$2`, scope.TenantID, poolID)
	if err != nil {
		return fmt.Errorf("delete pool: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PoolNodes resolves a pool's dynamic membership: enabled, non-archived,
// non-dead, non-blocked nodes whose trust is at least minTrustClass (T0 most
// trusted) and that match expression. Visibility is intentionally not filtered:
// pools are authenticated admin resources, so private nodes are allowed. The
// query is always tenant-scoped and deterministically ordered by display name
// and id. Re-evaluating this query on every render is what makes a pool repair
// itself when a node's tier or enabled state changes.
//
// An empty expression matches all eligible nodes (query.Build returns TRUE).
func (r *PoolRepository) PoolNodes(ctx context.Context, scope TenantScope, expression string, maxNodes int, minTrustClass string) ([]ProbeNode, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	trust := strings.TrimSpace(minTrustClass)
	if trust == "" {
		trust = DefaultPoolMinTrust
	}
	if !ValidPoolTrustClass(trust) {
		return nil, fmt.Errorf("invalid pool min trust class %q (want T0..T4)", trust)
	}
	if maxNodes == 0 {
		maxNodes = DefaultPoolMaxNodes
	}
	if maxNodes < 1 || maxNodes > MaxPoolNodes {
		return nil, fmt.Errorf("pool max nodes must be between 1 and %d", MaxPoolNodes)
	}
	where, qArgs, err := query.Build(expression, 3)
	if err != nil {
		return nil, fmt.Errorf("invalid pool query expression: %w", err)
	}
	args := []any{scope.TenantID, trust}
	args = append(args, qArgs...)
	limitParam := len(args) + 1
	args = append(args, maxNodes)

	sql := `SELECT id::text, protocol, server, port,
	               transport::text, security::text, mux::text, extra::text,
	               display_name, visibility, trust_class, tier
	        FROM nodes n
	        WHERE n.tenant_id = $1
	          AND n.enabled = true
	          AND n.archived_at IS NULL
	          AND n.tier NOT IN ('dead', 'archived')
	          AND NOT ('flag:blocked' = ANY(n.tag_keys))
	          AND array_position(ARRAY['T0','T1','T2','T3','T4']::text[], n.trust_class)
	              <= array_position(ARRAY['T0','T1','T2','T3','T4']::text[], $2)
	          AND (` + where + `)
	        ORDER BY n.display_name ASC, n.id ASC
	        LIMIT $` + fmt.Sprint(limitParam)
	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pool nodes: %w", err)
	}
	defer rows.Close()

	out := make([]ProbeNode, 0)
	for rows.Next() {
		var n ProbeNode
		if err := rows.Scan(&n.ID, &n.Protocol, &n.Server, &n.Port,
			&n.TransportJSON, &n.SecurityJSON, &n.MuxJSON, &n.ExtraJSON,
			&n.DisplayName, &n.Visibility, &n.TrustClass, &n.Tier); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

const poolColumns = `id::text, tenant_id::text, name, expression,
	COALESCE(saved_query_id::text, ''), strategy,
	COALESCE(lb_strategy, ''), COALESCE(route_rule_set_id::text, ''),
	min_trust_class, max_nodes,
	listen_addr, listen_port, enabled, daily_quota_bytes, rate_limit_bps,
	username, password, password_ciphertext, password_nonce, password_key_version,
	created_at, updated_at`

type poolScanner interface {
	Scan(dest ...any) error
}

func (r *PoolRepository) scanPoolRow(row poolScanner, p *Pool) (*Pool, error) {
	var (
		savedQueryID   pgtype.Text
		routeRuleSetID string
		legacyPassword string
		ciphertext     []byte
		nonce          []byte
		keyVersion     pgtype.Int4
	)
	if err := row.Scan(&p.ID, &p.TenantID, &p.Name, &p.Expression,
		&savedQueryID, &p.Strategy, &p.LBStrategy, &routeRuleSetID, &p.MinTrustClass, &p.MaxNodes,
		&p.ListenAddr, &p.ListenPort, &p.Enabled, &p.DailyQuotaBytes,
		&p.RateLimitBPS, &p.Username, &legacyPassword, &ciphertext, &nonce, &keyVersion,
		&p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if savedQueryID.Valid {
		p.SavedQueryID = savedQueryID.String
	}
	p.RouteRuleSetID = routeRuleSetID
	keyVersionInt := 0
	if keyVersion.Valid {
		keyVersionInt = int(keyVersion.Int32)
	}
	switch {
	case len(ciphertext) > 0:
		p.HasCustomPassword = true
		if len(nonce) == 0 || keyVersionInt <= 0 {
			return nil, fmt.Errorf("pool %s has an invalid password envelope", p.ID)
		}
		box := r.store.secretBoxOrNil()
		if box == nil {
			return nil, ErrPoolSecretNotConfigured
		}
		plaintext, err := box.Open(ciphertext, nonce,
			secret.PoolPasswordAssociatedData(canonicalUUID(p.TenantID), canonicalUUID(p.ID)), keyVersionInt)
		if err != nil {
			return nil, fmt.Errorf("open pool password: %w", err)
		}
		p.Password = string(plaintext)
	case legacyPassword != "":
		p.HasCustomPassword = true
		p.Password = legacyPassword
	}
	return p, nil
}

// SealLegacyPoolPasswords encrypts plaintext custom passwords left by
// pre-squash schemas and clears the legacy column. It is idempotent and is
// meant to run once at API startup after Store.SetSecretBox. It returns the
// number of rows sealed.
func (r *PoolRepository) SealLegacyPoolPasswords(ctx context.Context) (int, error) {
	box := r.store.secretBoxOrNil()
	if box == nil {
		return 0, ErrPoolSecretNotConfigured
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT id::text, tenant_id::text, password
		 FROM pools
		 WHERE password <> '' AND password_ciphertext IS NULL`)
	if err != nil {
		return 0, fmt.Errorf("list legacy pool passwords: %w", err)
	}
	type legacyPassword struct {
		id        string
		tenantID  string
		plaintext string
	}
	var items []legacyPassword
	for rows.Next() {
		var item legacyPassword
		if err := rows.Scan(&item.id, &item.tenantID, &item.plaintext); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan legacy pool password: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("list legacy pool passwords: %w", err)
	}
	rows.Close()

	sealed := 0
	for _, item := range items {
		ciphertext, nonce, version, err := box.Seal([]byte(item.plaintext),
			secret.PoolPasswordAssociatedData(item.tenantID, item.id))
		if err != nil {
			return sealed, fmt.Errorf("seal legacy pool password: %w", err)
		}
		tag, err := r.store.pool.Exec(ctx,
			`UPDATE pools
			 SET password_ciphertext=$3, password_nonce=$4, password_key_version=$5, password=''
			 WHERE tenant_id=$1::uuid AND id=$2::uuid AND password_ciphertext IS NULL`,
			item.tenantID, item.id, ciphertext, nonce, version)
		if err != nil {
			return sealed, fmt.Errorf("seal legacy pool password: %w", err)
		}
		sealed += int(tag.RowsAffected())
	}
	return sealed, nil
}

// canonicalUUID normalizes parsed UUID strings so associated data matches
// PostgreSQL's canonical text representation.
func canonicalUUID(value string) string {
	if parsed, err := uuid.Parse(value); err == nil {
		return parsed.String()
	}
	return value
}

func isPoolPortUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "listen_port")
}

// ValidatePoolName applies the same safety rules as the gateway renderer:
// non-empty, bounded, no surrounding whitespace, commas, CR/LF or control
// characters (the name becomes a YAML proxy-group reference and MATCH target).
func ValidatePoolName(name string) error { return model.ValidatePoolName(name) }

// ValidatePoolListenAddr accepts an IPv4/IPv6 address or "*" (Mihomo
// bind-address). Hostnames are rejected because the renderer binds directly.
func ValidatePoolListenAddr(addr string) error { return model.ValidatePoolListenAddr(addr) }

// ValidPoolStrategy reports whether s is one of the Mihomo group strategies a
// P4 pool can request.
func ValidPoolStrategy(s string) bool { return model.ValidPoolStrategy(s) }

// ValidPoolTrustClass reports whether s is T0..T4.
func ValidPoolTrustClass(s string) bool { return model.ValidPoolTrustClass(s) }
