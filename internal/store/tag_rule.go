package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"nodehub/internal/model"
	"nodehub/internal/query"
)

const (
	DefaultTagRulePriority = 100
	MinTagRulePriority     = model.MinTagRulePriority
	MaxTagRulePriority     = model.MaxTagRulePriority

	maxTagRuleNameLen      = 128
	maxTagRuleConditionLen = 4096

	ruleNodeChunkSize = 1000
)

// ErrRuleNameExists means another rule in the same tenant already uses the
// requested name. The database unique constraint is the authority.
var ErrRuleNameExists = model.ErrRuleNameExists

// TagRule/CreateTagRuleInput/UpdateTagRuleInput/TagRulePriority are neutral DTOs (see internal/model).
type TagRule = model.TagRule
type CreateTagRuleInput = model.CreateTagRuleInput
type UpdateTagRuleInput = model.UpdateTagRuleInput
type TagRulePriority = model.TagRulePriority

type TagRuleRepository struct {
	store *Store
}

func NewTagRuleRepository(s *Store) *TagRuleRepository {
	return &TagRuleRepository{store: s}
}

const tagRuleColumns = `id::text, tenant_id::text, name, condition, actions::text,
	priority, enabled, created_at, updated_at`

func (r *TagRuleRepository) Create(ctx context.Context, scope TenantScope, in CreateTagRuleInput) (*TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rule, err := normalizeCreateTagRuleInput(scope.TenantID, in)
	if err != nil {
		return nil, err
	}
	actions, err := marshalTagRuleActions(rule.Add, rule.Remove)
	if err != nil {
		return nil, err
	}
	err = r.store.pool.QueryRow(ctx,
		`INSERT INTO tag_rules (id, tenant_id, name, condition, actions, priority, enabled)
		 VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)
		 RETURNING created_at, updated_at`,
		rule.ID, rule.TenantID, rule.Name, rule.Condition, actions, rule.Priority, rule.Enabled).
		Scan(&rule.CreatedAt, &rule.UpdatedAt)
	if err != nil {
		if isTagRuleNameUniqueViolation(err) {
			return nil, ErrRuleNameExists
		}
		return nil, err
	}
	return rule, nil
}

// Update applies a partial change to one rule in the tenant. The current row
// is locked, merged with the patch and validated as a whole before writing.
func (r *TagRuleRepository) Update(ctx context.Context, scope TenantScope, id string, in UpdateTagRuleInput) (*TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid tag rule id: %w", err)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	current, err := scanTagRule(tx.QueryRow(ctx,
		`SELECT `+tagRuleColumns+` FROM tag_rules
		 WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, scope.TenantID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	next := *current
	if in.Name != nil {
		next.Name = *in.Name
	}
	if in.Condition != nil {
		next.Condition = *in.Condition
	}
	if in.Add != nil {
		next.Add = dedupeTagKeys(*in.Add)
	}
	if in.Remove != nil {
		next.Remove = dedupeTagKeys(*in.Remove)
	}
	if in.Priority != nil {
		next.Priority = *in.Priority
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if err := normalizeTagRuleFields(&next); err != nil {
		return nil, err
	}

	actions, err := marshalTagRuleActions(next.Add, next.Remove)
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx,
		`UPDATE tag_rules
		 SET name=$3, condition=$4, actions=$5::jsonb, priority=$6, enabled=$7, updated_at=now()
		 WHERE tenant_id=$1 AND id=$2
		 RETURNING created_at, updated_at`,
		scope.TenantID, id, next.Name, next.Condition, actions, next.Priority, next.Enabled).
		Scan(&next.CreatedAt, &next.UpdatedAt)
	if err != nil {
		if isTagRuleNameUniqueViolation(err) {
			return nil, ErrRuleNameExists
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &next, nil
}

// Reorder updates the priorities of the supplied rules in one transaction.
// The update is partial: rules absent from items keep their priority. Every id
// must belong to the tenant; if any does not, nothing is changed. Duplicate
// ids are rejected. Duplicate priorities are allowed.
func (r *TagRuleRepository) Reorder(ctx context.Context, scope TenantScope, items []TagRulePriority) ([]TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("at least one tag rule priority is required")
	}
	ids := make([]string, 0, len(items))
	priorities := make([]int32, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if _, err := uuid.Parse(item.ID); err != nil {
			return nil, fmt.Errorf("invalid tag rule id %q: %w", item.ID, err)
		}
		if _, ok := seen[item.ID]; ok {
			return nil, fmt.Errorf("duplicate tag rule id %q", item.ID)
		}
		if err := validateTagRulePriority(item.Priority); err != nil {
			return nil, err
		}
		seen[item.ID] = struct{}{}
		ids = append(ids, item.ID)
		priorities = append(priorities, int32(item.Priority))
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Verify the whole set belongs to the tenant before touching any row.
	var found int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM tag_rules WHERE tenant_id=$1 AND id = ANY($2::uuid[])`,
		scope.TenantID, ids).Scan(&found); err != nil {
		return nil, err
	}
	if found != len(items) {
		return nil, ErrNotFound
	}
	tag, err := tx.Exec(ctx,
		`UPDATE tag_rules t
		 SET priority = v.priority, updated_at = now()
		 FROM unnest($2::uuid[], $3::int[]) AS v(id, priority)
		 WHERE t.tenant_id=$1 AND t.id = v.id`,
		scope.TenantID, ids, priorities)
	if err != nil {
		return nil, err
	}
	if int(tag.RowsAffected()) != len(items) {
		return nil, ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return r.List(ctx, scope)
}

func (r *TagRuleRepository) List(ctx context.Context, scope TenantScope) ([]TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.list(ctx, scope, false)
}

// ListEnabled returns only enabled rules in evaluation order. The rules engine
// uses this to rebuild rule-origin effects.
func (r *TagRuleRepository) ListEnabled(ctx context.Context, scope TenantScope) ([]TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.list(ctx, scope, true)
}

func (r *TagRuleRepository) list(ctx context.Context, scope TenantScope, enabledOnly bool) ([]TagRule, error) {
	where := `tenant_id=$1`
	if enabledOnly {
		where += ` AND enabled`
	}
	rows, err := r.store.pool.Query(ctx,
		`SELECT `+tagRuleColumns+` FROM tag_rules WHERE `+where+`
		 ORDER BY priority ASC, id ASC`, scope.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TagRule
	for rows.Next() {
		rule, err := scanTagRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rule)
	}
	return out, rows.Err()
}

func (r *TagRuleRepository) Get(ctx context.Context, scope TenantScope, id string) (*TagRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, fmt.Errorf("invalid tag rule id: %w", err)
	}
	row := r.store.pool.QueryRow(ctx,
		`SELECT `+tagRuleColumns+` FROM tag_rules WHERE tenant_id=$1 AND id=$2`,
		scope.TenantID, id)
	rule, err := scanTagRule(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rule, nil
}

func (r *TagRuleRepository) Delete(ctx context.Context, scope TenantScope, id string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return fmt.Errorf("invalid tag rule id: %w", err)
	}
	tag, err := r.store.pool.Exec(ctx,
		`DELETE FROM tag_rules WHERE tenant_id=$1 AND id=$2`, scope.TenantID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertByName creates or updates a tag rule matching lower(name) for
// idempotent built-in GitHub auto-tagging synchronization.
func (r *TagRuleRepository) UpsertByName(ctx context.Context, scope TenantScope, in CreateTagRuleInput) (*TagRule, bool, error) {
	if err := scope.Validate(); err != nil {
		return nil, false, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, false, errors.New("tag rule name is required")
	}
	var existingID string
	err := r.store.pool.QueryRow(ctx, `
		SELECT id::text FROM tag_rules
		WHERE tenant_id = $1 AND lower(name) = lower($2)
		LIMIT 1
	`, scope.TenantID, name).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		created, err := r.Create(ctx, scope, in)
		if err != nil {
			return nil, false, err
		}
		return created, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("find tag rule by name: %w", err)
	}
	cond := in.Condition
	add := in.Add
	rem := in.Remove
	updated, err := r.Update(ctx, scope, existingID, UpdateTagRuleInput{
		Name:      &name,
		Condition: &cond,
		Add:       &add,
		Remove:    &rem,
		Priority:  in.Priority,
		Enabled:   in.Enabled,
	})
	if err != nil {
		return nil, false, err
	}
	return updated, false, nil
}

// RuleTx exposes tenant-scoped primitives for one rule rebuild transaction.
// All SQL stays in the store package; the rules service only sequences the
// operations. A RuleTx is valid only inside the WithTx callback.
type RuleTx struct {
	tx       pgx.Tx
	tenantID string
}

// WithTx runs fn in a single transaction scoped to scope. Any error rolls the
// whole rebuild back.
func (r *TagRuleRepository) WithTx(ctx context.Context, scope TenantScope, fn func(*RuleTx) error) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(&RuleTx{tx: tx, tenantID: scope.TenantID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteRuleOriginTags removes every rule-origin node_tag for the tenant and
// returns the distinct node IDs that were affected, so their tag_keys cache is
// recomputed even when no rule matches them any more.
func (t *RuleTx) DeleteRuleOriginTags(ctx context.Context) ([]string, error) {
	rows, err := t.tx.Query(ctx,
		`WITH deleted AS (
		   DELETE FROM node_tags
		   WHERE tenant_id=$1 AND origin='rule'
		   RETURNING node_id
		 )
		 SELECT DISTINCT node_id::text FROM deleted`, t.tenantID)
	if err != nil {
		return nil, fmt.Errorf("clear rule tags: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// CountMatchingNodes compiles a query expression and counts the tenant's
// non-archived nodes it matches. It backs the data-driven tag rule
// suggestions, which need a match count for candidate conditions.
func (r *TagRuleRepository) CountMatchingNodes(ctx context.Context, scope TenantScope, condition string) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return 0, errors.New("condition is required")
	}
	predicate, args, err := query.Build(condition, 2)
	if err != nil {
		return 0, fmt.Errorf("invalid condition: %w", err)
	}
	allArgs := append([]any{scope.TenantID}, args...)
	var count int
	if err := r.store.pool.QueryRow(ctx,
		`SELECT count(*)::int FROM nodes n
		 WHERE n.tenant_id=$1 AND n.archived_at IS NULL AND (`+predicate+`)`, allArgs...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// MatchNodes compiles a query expression with internal/query and returns the
// tenant's non-archived node IDs. Disabled nodes are intentionally included:
// rules should be able to tag a node before it is enabled. Archived nodes are
// excluded because they are out of the lifecycle.
func (t *RuleTx) MatchNodes(ctx context.Context, condition string) ([]string, error) {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return nil, errors.New("tag rule condition is required")
	}
	predicate, args, err := query.Build(condition, 2)
	if err != nil {
		return nil, fmt.Errorf("invalid tag rule condition: %w", err)
	}
	allArgs := append([]any{t.tenantID}, args...)
	rows, err := t.tx.Query(ctx,
		`SELECT n.id::text FROM nodes n
		 WHERE n.tenant_id=$1 AND n.archived_at IS NULL AND (`+predicate+`)`, allArgs...)
	if err != nil {
		return nil, fmt.Errorf("match tag rule nodes: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// AddRuleTags inserts origin='rule' rows. ON CONFLICT DO NOTHING protects an
// existing manual/auto row: the effective tag is present either way, and a
// manual row keeps its origin. Returns the number of rows actually inserted.
func (t *RuleTx) AddRuleTags(ctx context.Context, nodeIDs []string, add []TagKey) (int, error) {
	if len(nodeIDs) == 0 || len(add) == 0 {
		return 0, nil
	}
	// Defensive: callers should already validate the rule, but a RuleTx must
	// never materialize a reserved system namespace.
	if err := model.ValidateRuleTagActions(add, nil); err != nil {
		return 0, fmt.Errorf("add rule tags: %w", err)
	}
	tags := dedupeTagKeys(add)
	ids, err := ensureTagsTx(ctx, t.tx, t.tenantID, tags, false)
	if err != nil {
		return 0, err
	}

	batch := &pgx.Batch{}
	queued := 0
	total := 0
	flush := func() error {
		if queued == 0 {
			return nil
		}
		br := t.tx.SendBatch(ctx, batch)
		for i := 0; i < queued; i++ {
			ct, err := br.Exec()
			if err != nil {
				_ = br.Close()
				return fmt.Errorf("add rule tags: %w", err)
			}
			total += int(ct.RowsAffected())
		}
		if err := br.Close(); err != nil {
			return fmt.Errorf("add rule tags: %w", err)
		}
		batch = &pgx.Batch{}
		queued = 0
		return nil
	}

	for _, chunk := range chunkStrings(nodeIDs, ruleNodeChunkSize) {
		for _, nodeID := range chunk {
			for _, tag := range tags {
				tagID, ok := ids[tag.String()]
				if !ok {
					continue
				}
				batch.Queue(
					`INSERT INTO node_tags (tenant_id, node_id, tag_id, origin)
					 VALUES ($1,$2,$3,'rule')
					 ON CONFLICT (tenant_id, node_id, tag_id) DO NOTHING`,
					t.tenantID, nodeID, tagID)
				queued++
				if queued >= 2000 {
					if err := flush(); err != nil {
						return 0, err
					}
				}
			}
		}
	}
	if err := flush(); err != nil {
		return 0, err
	}
	return total, nil
}

// RemoveRuleTags deletes matching rows whose origin is rule or auto. Manual
// rows are never touched, so manual tags survive any rule removal. Returns the
// number of rows actually deleted.
func (t *RuleTx) RemoveRuleTags(ctx context.Context, nodeIDs []string, remove []TagKey) (int, error) {
	if len(nodeIDs) == 0 || len(remove) == 0 {
		return 0, nil
	}
	if err := model.ValidateRuleTagActions(nil, remove); err != nil {
		return 0, fmt.Errorf("remove rule tags: %w", err)
	}
	tags := dedupeTagKeys(remove)
	total := 0
	for _, chunk := range chunkStrings(nodeIDs, ruleNodeChunkSize) {
		for _, tag := range tags {
			ct, err := t.tx.Exec(ctx,
				`DELETE FROM node_tags nt
				 USING tags t
				 WHERE nt.tenant_id=$1 AND t.tenant_id=$1 AND nt.tag_id=t.id
				   AND nt.node_id = ANY($2::uuid[])
				   AND t.namespace=$3 AND t.value=$4
				   AND nt.origin IN ('rule','auto')`,
				t.tenantID, chunk, tag.Namespace, tag.Value)
			if err != nil {
				return 0, fmt.Errorf("remove rule tags: %w", err)
			}
			total += int(ct.RowsAffected())
		}
	}
	return total, nil
}

// RecalcTagKeys refreshes the derived nodes.tag_keys cache for the given nodes,
// using the same semantics as manual/system tag updates.
func (t *RuleTx) RecalcTagKeys(ctx context.Context, nodeIDs []string) error {
	for _, chunk := range chunkStrings(nodeIDs, 5000) {
		if err := recalcTagKeysTx(ctx, t.tx, t.tenantID, chunk); err != nil {
			return err
		}
	}
	return nil
}

// ValidateRuleTagActions is the exported validation used by the rules engine
// and future HTTP handlers. It rejects reserved system namespaces, malformed
// keys, duplicates and a key that appears in both add and remove.
func ValidateRuleTagActions(add, remove []TagKey) error {
	return model.ValidateRuleTagActions(add, remove)
}

func normalizeCreateTagRuleInput(tenantID string, in CreateTagRuleInput) (*TagRule, error) {
	priority := DefaultTagRulePriority
	if in.Priority != nil {
		priority = *in.Priority
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	rule := &TagRule{
		ID:       uuid.NewString(),
		TenantID: tenantID,
		Add:      dedupeTagKeys(in.Add),
		Remove:   dedupeTagKeys(in.Remove),
		Priority: priority,
		Enabled:  enabled,
	}
	rule.Name = in.Name
	rule.Condition = in.Condition
	if err := normalizeTagRuleFields(rule); err != nil {
		return nil, err
	}
	return rule, nil
}

// normalizeTagRuleFields trims and validates the name, condition, actions and
// priority of rule in place. It is shared by create and update so both paths
// enforce identical rules (including reserved namespaces and action overlap).
func normalizeTagRuleFields(rule *TagRule) error {
	name := strings.TrimSpace(rule.Name)
	if name == "" {
		return errors.New("tag rule name is required")
	}
	if len(name) > maxTagRuleNameLen {
		return fmt.Errorf("tag rule name must be at most %d bytes", maxTagRuleNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("tag rule name must not contain control characters")
		}
	}
	condition := strings.TrimSpace(rule.Condition)
	if condition == "" {
		return errors.New("tag rule condition is required")
	}
	if len(condition) > maxTagRuleConditionLen {
		return fmt.Errorf("tag rule condition must be at most %d bytes", maxTagRuleConditionLen)
	}
	for _, r := range condition {
		if unicode.IsControl(r) {
			return errors.New("tag rule condition must not contain control characters")
		}
	}
	if _, _, err := query.Build(condition, 2); err != nil {
		return fmt.Errorf("invalid tag rule condition: %w", err)
	}
	if err := model.ValidateRuleTagActions(rule.Add, rule.Remove); err != nil {
		return err
	}
	if err := validateTagRulePriority(rule.Priority); err != nil {
		return err
	}
	rule.Name = name
	rule.Condition = condition
	return nil
}

func validateTagRulePriority(priority int) error {
	if priority < MinTagRulePriority || priority > MaxTagRulePriority {
		return fmt.Errorf("tag rule priority must be between %d and %d", MinTagRulePriority, MaxTagRulePriority)
	}
	return nil
}

type tagRuleActions struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

func marshalTagRuleActions(add, remove []TagKey) (string, error) {
	actions := tagRuleActions{Add: tagKeyStrings(add), Remove: tagKeyStrings(remove)}
	b, err := json.Marshal(actions)
	if err != nil {
		return "", fmt.Errorf("marshal tag rule actions: %w", err)
	}
	return string(b), nil
}

func tagKeyStrings(keys []TagKey) []string {
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key.String())
	}
	return out
}

func dedupeTagKeys(keys []TagKey) []TagKey {
	if len(keys) < 2 {
		return append([]TagKey(nil), keys...)
	}
	seen := make(map[string]struct{}, len(keys))
	out := make([]TagKey, 0, len(keys))
	for _, key := range keys {
		s := key.String()
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, key)
	}
	return out
}

type tagRuleScanner interface {
	Scan(dest ...any) error
}

func scanTagRule(row tagRuleScanner) (*TagRule, error) {
	var rule TagRule
	var actionsJSON string
	if err := row.Scan(&rule.ID, &rule.TenantID, &rule.Name, &rule.Condition, &actionsJSON,
		&rule.Priority, &rule.Enabled, &rule.CreatedAt, &rule.UpdatedAt); err != nil {
		return nil, err
	}
	var actions tagRuleActions
	if err := json.Unmarshal([]byte(actionsJSON), &actions); err != nil {
		return nil, fmt.Errorf("decode tag rule actions: %w", err)
	}
	add, err := parseTagKeyStrings(actions.Add)
	if err != nil {
		return nil, fmt.Errorf("decode tag rule add actions: %w", err)
	}
	remove, err := parseTagKeyStrings(actions.Remove)
	if err != nil {
		return nil, fmt.Errorf("decode tag rule remove actions: %w", err)
	}
	rule.Add = add
	rule.Remove = remove
	return &rule, nil
}

func parseTagKeyStrings(values []string) ([]TagKey, error) {
	out := make([]TagKey, 0, len(values))
	for _, value := range values {
		namespace, tagValue, ok := strings.Cut(value, ":")
		if !ok || namespace == "" || tagValue == "" {
			return nil, fmt.Errorf("invalid action tag %q", value)
		}
		out = append(out, TagKey{Namespace: namespace, Value: tagValue})
	}
	return out, nil
}

func isTagRuleNameUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return strings.Contains(pgErr.ConstraintName, "name")
}

func chunkStrings(values []string, size int) [][]string {
	if len(values) == 0 {
		return nil
	}
	if size <= 0 {
		size = len(values)
	}
	out := make([][]string, 0, (len(values)+size-1)/size)
	for start := 0; start < len(values); start += size {
		end := start + size
		if end > len(values) {
			end = len(values)
		}
		out = append(out, values[start:end])
	}
	return out
}
