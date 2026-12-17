package store

import (
	"context"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// RuntimeResourcePool is the only resource type the P5 API currently
	// exposes. Chain and share are reserved by the schema.
	RuntimeResourcePool  = model.RuntimeResourcePool
	RuntimeResourceChain = model.RuntimeResourceChain
	RuntimeResourceShare = model.RuntimeResourceShare

	ConfigEngineMihomo  = model.ConfigEngineMihomo
	ConfigEngineSingBox = "sing-box"

	ConfigStatusDraft      = "draft"
	ConfigStatusActive     = "active"
	ConfigStatusSuperseded = "superseded"
	ConfigStatusRolledBack = "rolled_back"
	ConfigStatusFailed     = "failed"

	RuntimeActionApply    = model.RuntimeActionApply
	RuntimeActionRollback = model.RuntimeActionRollback
	RuntimeActionStop     = model.RuntimeActionStop

	RuntimeStatusPending  = "pending"
	RuntimeStatusActive   = "active"
	RuntimeStatusStopped  = model.RuntimeStatusStopped
	RuntimeStatusError    = "error"
	RuntimeStatusStopping = "stopping"

	// DefaultRuntimeType is the engine process that reconciles a binding. The
	// P5 control plane only writes mihomo bindings.
	DefaultRuntimeType = model.DefaultRuntimeType
)

var (
	// ErrNoRollbackVersion means no superseded or rolled-back version exists for
	// the resource. It wraps ErrNotFound so generic handling still treats it as
	// a missing row, while the API maps it to 409 no_rollback_version.
	ErrNoRollbackVersion = model.ErrNoRollbackVersion

	ErrInvalidResourceType  = errors.New("invalid runtime resource type")
	ErrInvalidEngine        = errors.New("invalid config engine")
	ErrInvalidRuntimeAction = errors.New("invalid runtime action")
)

// ConfigVersion is one immutable rendered engine config. Ciphertext and nonce
// are opaque here; the API uses internal/secret with
// ConfigVersionAssociatedData(tenantID, id) to seal and open them. Content is
// never returned by an HTTP endpoint in this slice.
type ConfigVersion = model.ConfigVersion

// CreateConfigVersionInput carries an already sealed config. ID is optional; the
// API sets it before sealing because the id is part of the associated data.
// When ContentRef is empty the store writes the conventional "db:<id>".
type CreateConfigVersionInput = model.CreateConfigVersionInput

// RuntimeBinding is the desired and last observed state of one resource's
// runtime. config_version_id is the target version for a pending apply or
// rollback, and the last applied version otherwise.
type RuntimeBinding = model.RuntimeBinding

const (
	DefaultRuntimeEventLimit = model.DefaultRuntimeEventLimit
	MaxRuntimeEventLimit     = model.MaxRuntimeEventLimit
)

// RuntimeEvent records one immutable desired-state request or observed
// reconciliation transition for a gateway resource.
type RuntimeEvent = model.RuntimeEvent

type GatewayRepository struct {
	store *Store
}

func NewGatewayRepository(s *Store) *GatewayRepository {
	return &GatewayRepository{store: s}
}

// ValidConfigResourceType reports whether s is a supported resource type.
func ValidConfigResourceType(s string) bool {
	switch s {
	case RuntimeResourcePool, RuntimeResourceChain, RuntimeResourceShare:
		return true
	default:
		return false
	}
}

// ValidConfigEngine reports whether s is a supported engine.
func ValidConfigEngine(s string) bool {
	switch s {
	case ConfigEngineMihomo, ConfigEngineSingBox:
		return true
	default:
		return false
	}
}

// ValidRuntimeAction reports whether s is a desired action.
func ValidRuntimeAction(s string) bool {
	switch s {
	case RuntimeActionApply, RuntimeActionRollback, RuntimeActionStop:
		return true
	default:
		return false
	}
}

func validateResourceTarget(resourceType, resourceID string) (string, error) {
	if !ValidConfigResourceType(resourceType) {
		return "", fmt.Errorf("%w: %q", ErrInvalidResourceType, resourceType)
	}
	return parseUUID("resource id", resourceID)
}

// CreateConfigVersion inserts a draft version with the next monotonically
// increasing version number for (tenant, resource, engine). An advisory
// transaction lock serializes concurrent writers; the unique constraint is the
// final guard.
func (r *GatewayRepository) CreateConfigVersion(ctx context.Context, scope TenantScope, in CreateConfigVersionInput) (*ConfigVersion, error) {
	if _, err := normalizeConfigVersionInput(scope, in); err != nil {
		return nil, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin config version: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cv, err := createConfigVersionTx(ctx, tx, scope, in)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit config version: %w", err)
	}
	return cv, nil
}

type normalizedConfigVersion struct {
	id         string
	resourceID string
	contentRef string
	checksum   string
}

func normalizeConfigVersionInput(scope TenantScope, in CreateConfigVersionInput) (normalizedConfigVersion, error) {
	var out normalizedConfigVersion
	if err := scope.Validate(); err != nil {
		return out, err
	}
	resourceID, err := validateResourceTarget(in.ResourceType, in.ResourceID)
	if err != nil {
		return out, err
	}
	if !ValidConfigEngine(in.Engine) {
		return out, fmt.Errorf("%w: %q", ErrInvalidEngine, in.Engine)
	}
	if len(in.ContentCiphertext) == 0 {
		return out, errors.New("config version: ciphertext is required")
	}
	if len(in.ContentNonce) == 0 {
		return out, errors.New("config version: nonce is required")
	}
	if in.KeyVersion <= 0 {
		return out, errors.New("config version: key version must be positive")
	}
	checksum := strings.TrimSpace(in.Checksum)
	if checksum == "" {
		return out, errors.New("config version: checksum is required")
	}
	id := in.ID
	if id == "" {
		id = uuid.NewString()
	} else if _, err := parseUUID("config version id", id); err != nil {
		return out, err
	}
	contentRef := strings.TrimSpace(in.ContentRef)
	if contentRef == "" {
		contentRef = "db:" + id
	}
	return normalizedConfigVersion{
		id: id, resourceID: resourceID, contentRef: contentRef, checksum: checksum,
	}, nil
}

// createConfigVersionTx shares the single-write and batch-write SQL. The
// caller owns the transaction; an error must roll it back.
func createConfigVersionTx(ctx context.Context, tx pgx.Tx, scope TenantScope, in CreateConfigVersionInput) (*ConfigVersion, error) {
	n, err := normalizeConfigVersionInput(scope, in)
	if err != nil {
		return nil, err
	}
	lockKey := scope.TenantID + "|" + in.ResourceType + "|" + n.resourceID + "|" + in.Engine
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return nil, fmt.Errorf("lock config version sequence: %w", err)
	}

	var version int
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1
		 FROM config_versions
		 WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3 AND engine = $4`,
		scope.TenantID, in.ResourceType, n.resourceID, in.Engine).Scan(&version); err != nil {
		return nil, fmt.Errorf("next config version: %w", err)
	}

	row := tx.QueryRow(ctx,
		`INSERT INTO config_versions
		 (id, tenant_id, resource_type, resource_id, engine, version, content_ref,
		  content_ciphertext, content_nonce, key_version, checksum, status)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		 RETURNING `+configVersionColumns,
		n.id, scope.TenantID, in.ResourceType, n.resourceID, in.Engine, version, n.contentRef,
		in.ContentCiphertext, in.ContentNonce, in.KeyVersion, n.checksum, ConfigStatusDraft)
	cv, err := scanConfigVersion(row)
	if err != nil {
		return nil, fmt.Errorf("create config version: %w", err)
	}
	return cv, nil
}

// GetConfigVersion returns one tenant-scoped version. Cross-tenant ids resolve
// to ErrNotFound.
func (r *GatewayRepository) GetConfigVersion(ctx context.Context, scope TenantScope, id string) (*ConfigVersion, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	versionID, err := parseUUID("config version id", id)
	if err != nil {
		return nil, err
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+configVersionColumns+`
		 FROM config_versions
		 WHERE tenant_id = $1 AND id = $2`, scope.TenantID, versionID)
	cv, err := scanConfigVersion(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get config version: %w", err)
	}
	return cv, nil
}

// ListConfigVersions returns a resource's versions newest first.
func (r *GatewayRepository) ListConfigVersions(ctx context.Context, scope TenantScope, resourceType, resourceID string) ([]ConfigVersion, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	resourceID, err := validateResourceTarget(resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+configVersionColumns+`
		 FROM config_versions
		 WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3
		 ORDER BY engine ASC, version DESC`,
		scope.TenantID, resourceType, resourceID)
	if err != nil {
		return nil, fmt.Errorf("list config versions: %w", err)
	}
	defer rows.Close()

	out := make([]ConfigVersion, 0)
	for rows.Next() {
		cv, err := scanConfigVersion(rows)
		if err != nil {
			return nil, fmt.Errorf("list config versions: %w", err)
		}
		out = append(out, *cv)
	}
	return out, rows.Err()
}

// RollbackCandidate returns the newest superseded or rolled-back version. Draft,
// active and failed versions are never rollback targets.
func (r *GatewayRepository) RollbackCandidate(ctx context.Context, scope TenantScope, resourceType, resourceID, engine string) (*ConfigVersion, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	resourceID, err := validateResourceTarget(resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	if !ValidConfigEngine(engine) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidEngine, engine)
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+configVersionColumns+`
		 FROM config_versions
		 WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3
		   AND engine = $4 AND status IN ('superseded', 'rolled_back')
		 ORDER BY version DESC
		 LIMIT 1`,
		scope.TenantID, resourceType, resourceID, engine)
	cv, err := scanConfigVersion(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoRollbackVersion
	}
	if err != nil {
		return nil, fmt.Errorf("rollback candidate: %w", err)
	}
	return cv, nil
}

// GetRuntimeBinding returns the binding for one resource and runtime type.
func (r *GatewayRepository) GetRuntimeBinding(ctx context.Context, scope TenantScope, resourceType, resourceID, runtimeType string) (*RuntimeBinding, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	resourceID, err := validateResourceTarget(resourceType, resourceID)
	if err != nil {
		return nil, err
	}
	runtimeType = strings.TrimSpace(runtimeType)
	if runtimeType == "" {
		return nil, errors.New("runtime type is required")
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+runtimeBindingColumns+`
		 FROM runtime_bindings
		 WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3
		   AND runtime_type = $4`,
		scope.TenantID, resourceType, resourceID, runtimeType)
	b, err := scanRuntimeBinding(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get runtime binding: %w", err)
	}
	return b, nil
}

// ListRuntimeBindingsForReconcile is a platform-worker query: it returns pending
// and active bindings across all tenants, oldest update first. Callers must
// treat the returned tenant id as authoritative and never mix rows.
func (r *GatewayRepository) ListRuntimeBindingsForReconcile(ctx context.Context) ([]RuntimeBinding, error) {
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+runtimeBindingColumns+`
		 FROM runtime_bindings
		 WHERE status IN ('pending', 'active')
		 ORDER BY updated_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list runtime bindings: %w", err)
	}
	defer rows.Close()

	out := make([]RuntimeBinding, 0)
	for rows.Next() {
		b, err := scanRuntimeBinding(rows)
		if err != nil {
			return nil, fmt.Errorf("list runtime bindings: %w", err)
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// RequestRuntimeAction upserts desired state and wakes the reconciler by setting
// status pending. Apply and rollback require versionID to belong to the same
// tenant and resource; stop may pass an empty version and retains the existing
// reference. It never starts or stops a process.
func (r *GatewayRepository) RequestRuntimeAction(ctx context.Context, scope TenantScope, resourceType, resourceID, action, versionID string) (*RuntimeBinding, error) {
	if _, _, err := normalizeRuntimeAction(scope, resourceType, resourceID, action, versionID); err != nil {
		return nil, err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin runtime action: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	b, err := requestRuntimeActionTx(ctx, tx, scope, resourceType, resourceID, action, versionID, uuid.NewString())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit runtime action: %w", err)
	}
	return b, nil
}

func normalizeRuntimeAction(scope TenantScope, resourceType, resourceID, action, versionID string) (string, string, error) {
	if err := scope.Validate(); err != nil {
		return "", "", err
	}
	resourceID, err := validateResourceTarget(resourceType, resourceID)
	if err != nil {
		return "", "", err
	}
	if !ValidRuntimeAction(action) {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidRuntimeAction, action)
	}
	versionID = strings.TrimSpace(versionID)
	if versionID != "" {
		versionID, err = parseUUID("config version id", versionID)
		if err != nil {
			return "", "", err
		}
	} else if action != RuntimeActionStop {
		return "", "", fmt.Errorf("runtime action %s requires a config version", action)
	}
	return resourceID, versionID, nil
}

// requestRuntimeActionTx shares the single-write and batch-write SQL. The
// caller owns the transaction; an error must roll it back.
func requestRuntimeActionTx(ctx context.Context, tx pgx.Tx, scope TenantScope, resourceType, resourceID, action, versionID, bindingID string) (*RuntimeBinding, error) {
	resourceID, versionID, err := normalizeRuntimeAction(scope, resourceType, resourceID, action, versionID)
	if err != nil {
		return nil, err
	}
	var versionArg any
	if versionID != "" {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT true FROM config_versions
			 WHERE tenant_id = $1 AND id = $2 AND resource_type = $3 AND resource_id = $4`,
			scope.TenantID, versionID, resourceType, resourceID).Scan(&exists); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("verify config version: %w", err)
		}
		versionArg = versionID
	}

	row := tx.QueryRow(ctx,
		`INSERT INTO runtime_bindings
		 (id, tenant_id, resource_type, resource_id, runtime_type, config_version_id,
		  desired_action, status)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,'pending')
		 ON CONFLICT (tenant_id, resource_type, resource_id, runtime_type) DO UPDATE SET
		   desired_action = EXCLUDED.desired_action,
		   config_version_id = COALESCE(EXCLUDED.config_version_id, runtime_bindings.config_version_id),
		   status = 'pending',
		   last_error = '',
		   updated_at = now()
		 RETURNING `+runtimeBindingColumns,
		bindingID, scope.TenantID, resourceType, resourceID, DefaultRuntimeType,
		versionArg, action)
	b, err := scanRuntimeBinding(row)
	if err != nil {
		return nil, fmt.Errorf("request runtime action: %w", err)
	}
	version, err := lookupConfigVersionNumberTx(ctx, tx, scope.TenantID, b.ConfigVersionID)
	if err != nil {
		return nil, fmt.Errorf("lookup config version for runtime event: %w", err)
	}
	if err := insertRuntimeEventTx(ctx, tx, RuntimeEvent{
		TenantID:        scope.TenantID,
		ResourceType:    resourceType,
		ResourceID:      resourceID,
		Engine:          b.RuntimeType,
		Action:          action,
		Status:          RuntimeStatusPending,
		ConfigVersionID: b.ConfigVersionID,
		Version:         version,
		RuntimeID:       b.RuntimeID,
	}); err != nil {
		return nil, fmt.Errorf("record runtime action event: %w", err)
	}
	return b, nil
}

// RuntimePlanInput is one already-sealed config version plus its desired
// binding, prepared by the API layer so the store never needs the secret key.
// ConfigVersionID must be chosen before sealing: it is part of the AEAD
// associated data.
type RuntimePlanInput = model.RuntimePlanInput

// RuntimePlanResult pairs the version and binding written for one input, in
// the same order as the inputs.
type RuntimePlanResult = model.RuntimePlanResult

// ApplyRuntimePlan writes every pool's config version and pending binding in
// one transaction. Any failure rolls back all of them, so a route apply can
// never leave a partial desired-state fan-out behind. Tenant scope is required
// and applied to every row.
func (r *GatewayRepository) ApplyRuntimePlan(ctx context.Context, scope TenantScope, inputs []RuntimePlanInput) ([]RuntimePlanResult, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []RuntimePlanResult{}, nil
	}
	versions := make([]CreateConfigVersionInput, len(inputs))
	for i, in := range inputs {
		versions[i] = CreateConfigVersionInput{
			ID: in.ConfigVersionID, ResourceType: RuntimeResourcePool,
			ResourceID: in.PoolID, Engine: in.Engine,
			ContentCiphertext: in.ContentCiphertext, ContentNonce: in.ContentNonce,
			KeyVersion: in.KeyVersion, Checksum: in.Checksum,
		}
		if _, err := normalizeConfigVersionInput(scope, versions[i]); err != nil {
			return nil, fmt.Errorf("runtime plan %d config version: %w", i, err)
		}
		if _, _, err := normalizeRuntimeAction(scope, RuntimeResourcePool, in.PoolID, RuntimeActionApply, in.ConfigVersionID); err != nil {
			return nil, fmt.Errorf("runtime plan %d runtime action: %w", i, err)
		}
	}

	// Acquire per-resource sequence locks in a stable order so two concurrent
	// applies touching the same pools cannot deadlock.
	order := make([]int, len(inputs))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return inputs[order[i]].PoolID < inputs[order[j]].PoolID })

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin runtime plan: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	out := make([]RuntimePlanResult, len(inputs))
	for _, i := range order {
		cv, err := createConfigVersionTx(ctx, tx, scope, versions[i])
		if err != nil {
			return nil, fmt.Errorf("runtime plan %d config version: %w", i, err)
		}
		binding, err := requestRuntimeActionTx(ctx, tx, scope, RuntimeResourcePool,
			inputs[i].PoolID, RuntimeActionApply, cv.ID, uuid.NewString())
		if err != nil {
			return nil, fmt.Errorf("runtime plan %d runtime action: %w", i, err)
		}
		out[i] = RuntimePlanResult{Binding: binding, ConfigVersion: cv}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit runtime plan: %w", err)
	}
	return out, nil
}

// MarkRuntimeActive records a successfully applied version. In one transaction
// it activates the target, supersedes the previous active version (or marks it
// rolled_back when the desired action was rollback), and marks the binding
// healthy. The partial unique index guarantees a single active version.
func (r *GatewayRepository) MarkRuntimeActive(ctx context.Context, bindingID, runtimeID, versionID string) error {
	bindingID, err := parseUUID("runtime binding id", bindingID)
	if err != nil {
		return err
	}
	versionID, err = parseUUID("config version id", versionID)
	if err != nil {
		return err
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin runtime activation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		tenantID     string
		resourceType string
		resourceID   string
		desired      string
	)
	if err := tx.QueryRow(ctx,
		`SELECT tenant_id::text, resource_type, resource_id::text, desired_action
		 FROM runtime_bindings
		 WHERE id = $1
		 FOR UPDATE`, bindingID).Scan(&tenantID, &resourceType, &resourceID, &desired); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock runtime binding: %w", err)
	}

	var (
		engine  string
		version int
	)
	if err := tx.QueryRow(ctx,
		`SELECT engine, version FROM config_versions
		 WHERE tenant_id = $1 AND id = $2 AND resource_type = $3 AND resource_id = $4`,
		tenantID, versionID, resourceType, resourceID).Scan(&engine, &version); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("load target config version: %w", err)
	}

	previousStatus := ConfigStatusSuperseded
	if desired == RuntimeActionRollback {
		previousStatus = ConfigStatusRolledBack
	}
	if _, err := tx.Exec(ctx,
		`UPDATE config_versions
		 SET status = $5
		 WHERE tenant_id = $1 AND resource_type = $2 AND resource_id = $3
		   AND engine = $4 AND status = 'active' AND id <> $6`,
		tenantID, resourceType, resourceID, engine, previousStatus, versionID); err != nil {
		return fmt.Errorf("supersede previous config version: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE config_versions
		 SET status = 'active', activated_at = now(), error = ''
		 WHERE tenant_id = $1 AND id = $2`,
		tenantID, versionID); err != nil {
		return fmt.Errorf("activate config version: %w", err)
	}

	tag, err := tx.Exec(ctx,
		`UPDATE runtime_bindings
		 SET status = 'active', runtime_id = $2, config_version_id = $3,
		     last_error = '', last_health_at = now(), updated_at = now()
		 WHERE id = $1`,
		bindingID, strings.TrimSpace(runtimeID), versionID)
	if err != nil {
		return fmt.Errorf("activate runtime binding: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := insertRuntimeEventTx(ctx, tx, RuntimeEvent{
		TenantID:        tenantID,
		ResourceType:    resourceType,
		ResourceID:      resourceID,
		Engine:          engine,
		Action:          desired,
		Status:          RuntimeStatusActive,
		ConfigVersionID: versionID,
		Version:         version,
		RuntimeID:       strings.TrimSpace(runtimeID),
	}); err != nil {
		return fmt.Errorf("record runtime activation event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime activation: %w", err)
	}
	return nil
}

// MarkRuntimeError records a failed reconciliation attempt. The target version
// is left untouched.
func (r *GatewayRepository) MarkRuntimeError(ctx context.Context, bindingID, message string) error {
	bindingID, err := parseUUID("runtime binding id", bindingID)
	if err != nil {
		return err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin mark runtime error: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		tenantID        string
		resourceType    string
		resourceID      string
		engine          string
		runtimeID       string
		configVersionID string
		desiredAction   string
	)
	err = tx.QueryRow(ctx,
		`UPDATE runtime_bindings
		 SET status = 'error', last_error = $2, updated_at = now()
		 WHERE id = $1
		 RETURNING tenant_id::text, resource_type, resource_id::text, runtime_type,
		           runtime_id, COALESCE(config_version_id::text, ''), desired_action`,
		bindingID, message).Scan(&tenantID, &resourceType, &resourceID, &engine, &runtimeID, &configVersionID, &desiredAction)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("mark runtime error: %w", err)
	}
	version, err := lookupConfigVersionNumberTx(ctx, tx, tenantID, configVersionID)
	if err != nil {
		return fmt.Errorf("lookup config version for runtime error: %w", err)
	}
	if err := insertRuntimeEventTx(ctx, tx, RuntimeEvent{
		TenantID:        tenantID,
		ResourceType:    resourceType,
		ResourceID:      resourceID,
		Engine:          engine,
		Action:          desiredAction,
		Status:          RuntimeStatusError,
		ConfigVersionID: configVersionID,
		Version:         version,
		RuntimeID:       runtimeID,
		Message:         message,
	}); err != nil {
		return fmt.Errorf("record runtime error event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime error: %w", err)
	}
	return nil
}

// MarkRuntimeStopped records a stopped runtime and keeps the last config
// version reference for status display.
func (r *GatewayRepository) MarkRuntimeStopped(ctx context.Context, bindingID string) error {
	return r.markRuntimeStopped(ctx, bindingID, "")
}

// DeleteResourceState removes runtime bindings and config versions for a
// deleted resource. It is used when a pool is deleted so the gateway reconciler
// does not keep trying to load a nonexistent pool. The caller should delete the
// resource first; the operations are tenant-scoped.
func (r *GatewayRepository) DeleteResourceState(ctx context.Context, scope TenantScope, resourceType, resourceID string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	resourceID, err := validateResourceTarget(resourceType, resourceID)
	if err != nil {
		return err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`DELETE FROM gateway_runtime_events
		 WHERE tenant_id=$1 AND resource_type=$2 AND resource_id=$3`,
		scope.TenantID, resourceType, resourceID); err != nil {
		return fmt.Errorf("delete runtime events: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM runtime_bindings
		 WHERE tenant_id=$1 AND resource_type=$2 AND resource_id=$3`,
		scope.TenantID, resourceType, resourceID); err != nil {
		return fmt.Errorf("delete runtime bindings: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM config_versions
		 WHERE tenant_id=$1 AND resource_type=$2 AND resource_id=$3`,
		scope.TenantID, resourceType, resourceID); err != nil {
		return fmt.Errorf("delete config versions: %w", err)
	}
	return tx.Commit(ctx)
}

// MarkRuntimeQuotaExceeded records that the gateway stopped a pool runtime
// because a per-user daily quota was reached. It sets status to stopped, keeps
// the last config version reference for status display, and stores a
// human-readable reason in last_error. The binding id comes from the
// reconciler's tenant-scoped row; ids are globally unique.
func (r *GatewayRepository) MarkRuntimeQuotaExceeded(ctx context.Context, bindingID, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "daily quota exceeded"
	}
	return r.markRuntimeStopped(ctx, bindingID, message)
}

func (r *GatewayRepository) markRuntimeStopped(ctx context.Context, bindingID, message string) error {
	bindingID, err := parseUUID("runtime binding id", bindingID)
	if err != nil {
		return err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin mark runtime stopped: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		tenantID        string
		resourceType    string
		resourceID      string
		engine          string
		runtimeID       string
		configVersionID string
	)
	err = tx.QueryRow(ctx,
		`UPDATE runtime_bindings
		 SET status = 'stopped', last_error = $2, updated_at = now()
		 WHERE id = $1
		 RETURNING tenant_id::text, resource_type, resource_id::text, runtime_type,
		           runtime_id, COALESCE(config_version_id::text, '')`,
		bindingID, message).Scan(&tenantID, &resourceType, &resourceID, &engine, &runtimeID, &configVersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("mark runtime stopped: %w", err)
	}
	version, err := lookupConfigVersionNumberTx(ctx, tx, tenantID, configVersionID)
	if err != nil {
		return fmt.Errorf("lookup config version for stopped event: %w", err)
	}
	if err := insertRuntimeEventTx(ctx, tx, RuntimeEvent{
		TenantID:        tenantID,
		ResourceType:    resourceType,
		ResourceID:      resourceID,
		Engine:          engine,
		Action:          RuntimeActionStop,
		Status:          RuntimeStatusStopped,
		ConfigVersionID: configVersionID,
		Version:         version,
		RuntimeID:       runtimeID,
		Message:         message,
	}); err != nil {
		return fmt.Errorf("record runtime stopped event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime stopped: %w", err)
	}
	return nil
}

// ListRuntimeEvents returns the newest gateway runtime events for a tenant,
// optionally narrowed to one resource type and resource id.
func (r *GatewayRepository) ListRuntimeEvents(ctx context.Context, scope TenantScope, resourceType, resourceID string, limit int) ([]RuntimeEvent, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = DefaultRuntimeEventLimit
	}
	if limit > MaxRuntimeEventLimit {
		limit = MaxRuntimeEventLimit
	}
	resourceType = strings.TrimSpace(resourceType)
	resourceID = strings.TrimSpace(resourceID)
	args := []any{scope.TenantID}
	conds := []string{"e.tenant_id = $1"}
	if resourceType != "" {
		if !ValidConfigResourceType(resourceType) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidResourceType, resourceType)
		}
		args = append(args, resourceType)
		conds = append(conds, fmt.Sprintf("e.resource_type = $%d", len(args)))
	}
	if resourceID != "" {
		parsedID, err := parseUUID("resource id", resourceID)
		if err != nil {
			return nil, err
		}
		args = append(args, parsedID)
		conds = append(conds, fmt.Sprintf("e.resource_id = $%d", len(args)))
	}
	args = append(args, limit)
	query := fmt.Sprintf(
		`SELECT e.id::text, e.tenant_id::text, e.resource_type, e.resource_id::text,
		        COALESCE(p.name, ''), e.engine, e.action, e.status,
		        COALESCE(e.config_version_id::text, ''), e.version, e.runtime_id,
		        e.message, e.occurred_at
		 FROM gateway_runtime_events e
		 LEFT JOIN pools p
		   ON p.tenant_id = e.tenant_id
		  AND e.resource_type = 'pool'
		  AND p.id = e.resource_id
		 WHERE %s
		 ORDER BY e.occurred_at DESC, e.id DESC
		 LIMIT $%d`,
		strings.Join(conds, " AND "), len(args))

	rows, err := r.store.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list runtime events: %w", err)
	}
	defer rows.Close()

	out := make([]RuntimeEvent, 0)
	for rows.Next() {
		var ev RuntimeEvent
		if err := rows.Scan(&ev.ID, &ev.TenantID, &ev.ResourceType, &ev.ResourceID,
			&ev.ResourceName, &ev.Engine, &ev.Action, &ev.Status,
			&ev.ConfigVersionID, &ev.Version, &ev.RuntimeID,
			&ev.Message, &ev.OccurredAt); err != nil {
			return nil, fmt.Errorf("scan runtime event: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func lookupConfigVersionNumberTx(ctx context.Context, tx pgx.Tx, tenantID, versionID string) (int, error) {
	if strings.TrimSpace(versionID) == "" {
		return 0, nil
	}
	var version int
	err := tx.QueryRow(ctx,
		`SELECT version FROM config_versions WHERE tenant_id = $1 AND id = $2`,
		tenantID, versionID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return version, nil
}

func insertRuntimeEventTx(ctx context.Context, tx pgx.Tx, ev RuntimeEvent) error {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if strings.TrimSpace(ev.Engine) == "" {
		ev.Engine = DefaultRuntimeType
	}
	var versionIDArg any
	if strings.TrimSpace(ev.ConfigVersionID) != "" {
		versionIDArg = ev.ConfigVersionID
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO gateway_runtime_events
		 (id, tenant_id, resource_type, resource_id, engine, action, status,
		  config_version_id, version, runtime_id, message)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		ev.ID, ev.TenantID, ev.ResourceType, ev.ResourceID, ev.Engine, ev.Action, ev.Status,
		versionIDArg, ev.Version, strings.TrimSpace(ev.RuntimeID), ev.Message)
	return err
}

// MarkRuntimeHealth records a successful health check without changing the
// desired action or status.
func (r *GatewayRepository) MarkRuntimeHealth(ctx context.Context, bindingID string) error {
	bindingID, err := parseUUID("runtime binding id", bindingID)
	if err != nil {
		return err
	}
	tag, err := r.store.pool.Exec(ctx,
		`UPDATE runtime_bindings
		 SET last_health_at = now(), updated_at = now()
		 WHERE id = $1`, bindingID)
	if err != nil {
		return fmt.Errorf("mark runtime health: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const configVersionColumns = `id::text, tenant_id::text, resource_type, resource_id::text,
	engine, version, content_ref, content_ciphertext, content_nonce, key_version,
	checksum, status, error, created_at, activated_at`

type configVersionScanner interface {
	Scan(dest ...any) error
}

func scanConfigVersion(row configVersionScanner) (*ConfigVersion, error) {
	var (
		cv          ConfigVersion
		activatedAt pgtype.Timestamptz
	)
	if err := row.Scan(&cv.ID, &cv.TenantID, &cv.ResourceType, &cv.ResourceID,
		&cv.Engine, &cv.Version, &cv.ContentRef, &cv.ContentCiphertext, &cv.ContentNonce,
		&cv.KeyVersion, &cv.Checksum, &cv.Status, &cv.Error, &cv.CreatedAt, &activatedAt); err != nil {
		return nil, err
	}
	if activatedAt.Valid {
		t := activatedAt.Time
		cv.ActivatedAt = &t
	}
	return &cv, nil
}

const runtimeBindingColumns = `id::text, tenant_id::text, resource_type, resource_id::text,
	runtime_type, runtime_id, COALESCE(config_version_id::text, ''), desired_action,
	status, last_error, last_health_at, created_at, updated_at`

type runtimeBindingScanner interface {
	Scan(dest ...any) error
}

func scanRuntimeBinding(row runtimeBindingScanner) (*RuntimeBinding, error) {
	var (
		b            RuntimeBinding
		lastHealthAt pgtype.Timestamptz
	)
	if err := row.Scan(&b.ID, &b.TenantID, &b.ResourceType, &b.ResourceID,
		&b.RuntimeType, &b.RuntimeID, &b.ConfigVersionID, &b.DesiredAction,
		&b.Status, &b.LastError, &lastHealthAt, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return nil, err
	}
	if lastHealthAt.Valid {
		t := lastHealthAt.Time
		b.LastHealthAt = &t
	}
	return &b, nil
}

// ListRuntimeBindingsByResource returns the tenant's runtime bindings for one
// resource type and runtime type, keyed by resource id. One query replaces the
// per-pool status fan-out.
func (r *GatewayRepository) ListRuntimeBindingsByResource(ctx context.Context, scope TenantScope, resourceType, runtimeType string) (map[string]RuntimeBinding, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+runtimeBindingColumns+`
		 FROM runtime_bindings
		 WHERE tenant_id = $1 AND resource_type = $2 AND runtime_type = $3`,
		scope.TenantID, resourceType, runtimeType)
	if err != nil {
		return nil, fmt.Errorf("list runtime bindings: %w", err)
	}
	defer rows.Close()

	out := make(map[string]RuntimeBinding)
	for rows.Next() {
		b, err := scanRuntimeBinding(rows)
		if err != nil {
			return nil, fmt.Errorf("list runtime bindings: %w", err)
		}
		out[b.ResourceID] = *b
	}
	return out, rows.Err()
}
