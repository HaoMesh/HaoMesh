package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"haomesh/internal/model"
	"haomesh/internal/query"
)

// NodeSortKey is the public node-list sort key. It covers direct node columns,
// the two maintained list columns (sort_name, last_checked_at) and the five
// P2-derived metric columns maintained by migration 000031 (latency,
// throughput, country, unlock rank and unlock granted count).
// Node sort/group types and constants are neutral DTOs (see internal/model).
type NodeSortKey = model.NodeSortKey

const (
	NodeSortLastSeen       = model.NodeSortLastSeen
	NodeSortScore          = model.NodeSortScore
	NodeSortTier           = model.NodeSortTier
	NodeSortTrust          = model.NodeSortTrust
	NodeSortProtocol       = model.NodeSortProtocol
	NodeSortName           = model.NodeSortName
	NodeSortEnabled        = model.NodeSortEnabled
	NodeSortReachability   = model.NodeSortReachability
	NodeSortLastChecked    = model.NodeSortLastChecked
	NodeSortSourceCategory = model.NodeSortSourceCategory
	NodeSortEndpoint       = model.NodeSortEndpoint
	NodeSortLatency        = model.NodeSortLatency
	NodeSortThroughput     = model.NodeSortThroughput
	NodeSortCountry        = model.NodeSortCountry
	NodeSortUnlock         = model.NodeSortUnlock
	NodeSortUnlockCount    = model.NodeSortUnlockCount
)

type NodeSortDir = model.NodeSortDir

const (
	NodeSortAsc  = model.NodeSortAsc
	NodeSortDesc = model.NodeSortDesc
)

type NodeGroupKey = model.NodeGroupKey

const (
	NodeGroupTier           = model.NodeGroupTier
	NodeGroupProtocol       = model.NodeGroupProtocol
	NodeGroupTrust          = model.NodeGroupTrust
	NodeGroupVisibility     = model.NodeGroupVisibility
	NodeGroupSourceCategory = model.NodeGroupSourceCategory
	NodeGroupCountry        = model.NodeGroupCountry
	NodeGroupEnabled        = model.NodeGroupEnabled
)

var (
	ErrInvalidSort    = model.ErrInvalidSort
	ErrInvalidDir     = model.ErrInvalidDir
	ErrInvalidCursor  = model.ErrInvalidCursor
	ErrInvalidQuery   = model.ErrInvalidQuery
	ErrInvalidGroupBy = model.ErrInvalidGroupBy
	ErrInvalidGroup   = model.ErrInvalidGroup
)

// nodeCountryExpr is the single country expression shared by grouping, the
// facets dimension and the q=country filter (query.Build uses the same shape
// over the same column). The node country is a probe measurement held in
// metric_country; a NULL, empty or whitespace-only measurement collapses into
// the empty-string unknown-country bucket. The write path stores
// UPPER(TRIM(country)) and this expression uppercases again so historical rows
// written before that normalization (and any directly-seeded rows) still land
// in one bucket per ISO code instead of splitting on casing.
const nodeCountryExpr = `UPPER(COALESCE(NULLIF(TRIM(n.metric_country), ''), ''))`

// nodeGroupExpr maps a grouping dimension to the SQL expression over the
// `nodes n` alias. The expression always yields text so the group rows scan
// into one string without per-dimension type handling. Country collapses NULL
// and the empty string into one unknown-country bucket; enabled renders the
// canonical true/false text used by the facets endpoint.
func nodeGroupExpr(key NodeGroupKey) (string, bool) {
	switch key {
	case NodeGroupTier:
		return "n.tier", true
	case NodeGroupProtocol:
		return "n.protocol", true
	case NodeGroupTrust:
		return "n.trust_class", true
	case NodeGroupVisibility:
		return "n.visibility", true
	case NodeGroupSourceCategory:
		return "n.source_category", true
	case NodeGroupCountry:
		return nodeCountryExpr, true
	case NodeGroupEnabled:
		return `CASE WHEN n.enabled THEN 'true' ELSE 'false' END`, true
	default:
		return "", false
	}
}

// ValidateNodeGroup checks a group value against the dimension's domain. The
// five categorical dimensions accept any non-empty, UTF-8 text value without a
// NUL byte (text columns reject NUL, and invalid UTF-8 would surface as a
// database encoding error); an unknown value simply matches no nodes. Country
// additionally accepts the empty string, which is the unknown-country bucket.
// Enabled only accepts "true"/"false".
func ValidateNodeGroup(key NodeGroupKey, value string) error {
	return model.ValidateNodeGroup(key, value)
}

const (
	// defaultNodePageLimit keeps the pre-D-049 default. maxNodePageLimit is
	// the hard cap already enforced by the API and the export-free list.
	defaultNodePageLimit = 50
	maxNodePageLimit     = 500
)

// nodeTierRankExpr and nodeReachabilityRankExpr are the SQL expressions the
// list sorts on. They match the frontend comparator (TIER_RANK and the
// reachability rank 0/1/2) and the expression indexes in migration 000028.
const (
	nodeTierRankExpr = `CASE n.tier
	    WHEN 'core' THEN 0
	    WHEN 'good' THEN 1
	    WHEN 'probation' THEN 2
	    WHEN 'flaky' THEN 3
	    WHEN 'dead' THEN 4
	    WHEN 'archived' THEN 5
	    ELSE 6
	END`
	nodeReachabilityRankExpr = `CASE
	    WHEN n.last_probe_ok IS TRUE THEN 0
	    WHEN n.last_probe_ok IS NULL THEN 1
	    ELSE 2
	END`
)

func tierRankOf(tier string) int {
	switch tier {
	case "core":
		return 0
	case "good":
		return 1
	case "probation":
		return 2
	case "flaky":
		return 3
	case "dead":
		return 4
	case "archived":
		return 5
	default:
		return 6
	}
}

func reachabilityRankOf(ok *bool) int {
	switch {
	case ok == nil:
		return 1
	case *ok:
		return 0
	default:
		return 2
	}
}

// ParseNodeSort validates a sort query parameter. An empty value selects the
// historical default.
func ParseNodeSort(v string) (NodeSortKey, error) { return model.ParseNodeSort(v) }

// ParseNodeSortDir validates a dir query parameter. An empty value selects the
// historical default.
func ParseNodeSortDir(v string) (NodeSortDir, error) { return model.ParseNodeSortDir(v) }

type nodeSortKind int

const (
	nodeSortTime nodeSortKind = iota
	nodeSortNumeric
	nodeSortText
	nodeSortBool
	// nodeSortRank is an integer semantic rank (tier, reachability) computed
	// by a CASE expression.
	nodeSortRank
	// nodeSortEndpoint is the composite key (server COLLATE "C", port).
	nodeSortEndpoint
)

// nodeSortSpec maps a public sort key to the SQL expression over the `nodes n`
// alias. Text expressions pin COLLATE "C" so ORDER BY and the keyset predicate
// use the same byte-wise ordering as the migration 000028 indexes.
type nodeSortSpec struct {
	expr     string
	kind     nodeSortKind
	nullable bool
	// cast optionally pins the SQL type of a numeric cursor parameter. The
	// cursor body stays canonical decimal text, but int/bigint columns need an
	// exact-type parameter to keep the row comparison in the index condition;
	// comparing an int column against numeric turns the predicate into a
	// filter and defeats the keyset index scan.
	cast string
}

func nodeSortSpecFor(key NodeSortKey) (nodeSortSpec, bool) {
	switch key {
	case NodeSortLastSeen:
		return nodeSortSpec{expr: "n.last_seen_at", kind: nodeSortTime}, true
	case NodeSortScore:
		return nodeSortSpec{expr: "n.score", kind: nodeSortNumeric}, true
	case NodeSortTier:
		return nodeSortSpec{expr: nodeTierRankExpr, kind: nodeSortRank}, true
	case NodeSortTrust:
		return nodeSortSpec{expr: `n.trust_class COLLATE "C"`, kind: nodeSortText}, true
	case NodeSortProtocol:
		return nodeSortSpec{expr: `n.protocol COLLATE "C"`, kind: nodeSortText}, true
	case NodeSortName:
		return nodeSortSpec{expr: `n.sort_name COLLATE "C"`, kind: nodeSortText}, true
	case NodeSortEnabled:
		return nodeSortSpec{expr: "n.enabled", kind: nodeSortBool}, true
	case NodeSortReachability:
		return nodeSortSpec{expr: nodeReachabilityRankExpr, kind: nodeSortRank}, true
	case NodeSortLastChecked:
		return nodeSortSpec{expr: "n.last_checked_at", kind: nodeSortTime, nullable: true}, true
	case NodeSortSourceCategory:
		return nodeSortSpec{expr: `n.source_category COLLATE "C"`, kind: nodeSortText}, true
	case NodeSortEndpoint:
		return nodeSortSpec{kind: nodeSortEndpoint}, true
	case NodeSortLatency:
		return nodeSortSpec{expr: "n.metric_latency_ms", kind: nodeSortNumeric, nullable: true, cast: "int4"}, true
	case NodeSortThroughput:
		return nodeSortSpec{expr: "n.metric_throughput_bps", kind: nodeSortNumeric, nullable: true, cast: "int8"}, true
	case NodeSortCountry:
		return nodeSortSpec{expr: `NULLIF(n.metric_country, '') COLLATE "C"`, kind: nodeSortText, nullable: true}, true
	case NodeSortUnlock:
		return nodeSortSpec{expr: "n.metric_unlock_rank", kind: nodeSortRank, nullable: true}, true
	case NodeSortUnlockCount:
		return nodeSortSpec{expr: "n.metric_unlock_granted", kind: nodeSortNumeric, nullable: true, cast: "int4"}, true
	default:
		return nodeSortSpec{}, false
	}
}

// NodeSearchInput is one node-list page request. Sort and Dir are validated by
// SearchPage; zero values mean last_seen DESC, the pre-D-049 order. GroupBy and
// Group optionally restrict the page to one group bucket; both are interpreted
// together (an explicit empty Group is valid for GroupBy=country).
// NodeSearchInput/NodeSearchResult are neutral DTOs (see internal/model).
type NodeSearchInput = model.NodeSearchInput
type NodeSearchResult = model.NodeSearchResult

// nodeVisiblePredicate keeps a node in the node catalog while it either has
// no sighting at all (a node no source owns), or at least one sighting from a
// source that is switched on and not archived. Every sighting, active or
// superseded, records that the source contributed the node, so switching a
// source off in Sources hides every node only that source ever provided; a
// node another enabled source still (or once) listed stays visible, and
// switching the source back on brings its nodes back. Shared by every
// node-management read (list, stats, facets, groups) so their counts agree.
const nodeVisiblePredicate = `(
		NOT EXISTS (SELECT 1 FROM sightings vs WHERE vs.tenant_id = n.tenant_id AND vs.node_id = n.id)
		OR EXISTS (
			SELECT 1 FROM sightings vs
			JOIN sources vsrc ON vsrc.id = vs.source_id AND vsrc.tenant_id = vs.tenant_id
			WHERE vs.tenant_id = n.tenant_id AND vs.node_id = n.id
			  AND vsrc.enabled AND vsrc.archived_at IS NULL
		)
	)`

// buildNodeWhere compiles the shared list/stats/facets predicate. $1 is the
// tenant id; query parameters start at $2. The flag:blocked exclusion is part
// of every read path, matching the pre-D-049 list. When groupBy is set, the
// group predicate is ANDed with q and its parameter is appended to qArgs.
func buildNodeWhere(q string, groupBy NodeGroupKey, group string) (string, []any, error) {
	where, qArgs, err := query.Build(q, 2)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrInvalidQuery, err)
	}
	sql := `n.tenant_id = $1 AND NOT ('flag:blocked' = ANY(n.tag_keys)) AND ` + nodeVisiblePredicate + ` AND (` + where + `)`
	if groupBy == "" {
		if group != "" {
			return "", nil, fmt.Errorf("%w: group requires groupBy", ErrInvalidGroupBy)
		}
		return sql, qArgs, nil
	}
	expr, ok := nodeGroupExpr(groupBy)
	if !ok {
		return "", nil, fmt.Errorf("%w: %q", ErrInvalidGroupBy, groupBy)
	}
	if err := ValidateNodeGroup(groupBy, group); err != nil {
		return "", nil, err
	}
	// Country values are ISO codes and therefore case-insensitive; clients may
	// send the lowercase form used by q while group keys are canonical uppercase.
	if groupBy == NodeGroupCountry {
		sql += fmt.Sprintf(` AND UPPER(%s) = UPPER($%d)`, expr, len(qArgs)+2)
	} else {
		sql += fmt.Sprintf(` AND (%s) = $%d`, expr, len(qArgs)+2)
	}
	qArgs = append(qArgs, group)
	return sql, qArgs, nil
}

// SearchPage returns one keyset page ordered by the requested key. The inner
// query applies WHERE/ORDER BY/LIMIT and the outer query runs the LATERAL
// projections only for the returned page, so derived columns never widen the
// sort or filter stage.
func (r *NodeRepository) SearchPage(ctx context.Context, scope TenantScope, in NodeSearchInput) (NodeSearchResult, error) {
	var result NodeSearchResult
	if err := scope.Validate(); err != nil {
		return result, err
	}
	sortKey, err := ParseNodeSort(string(in.Sort))
	if err != nil {
		return result, err
	}
	dir, err := ParseNodeSortDir(string(in.Dir))
	if err != nil {
		return result, err
	}
	var sort2Key NodeSortKey
	var dir2 NodeSortDir
	if in.Sort2 != "" {
		sort2Key, err = ParseNodeSort(string(in.Sort2))
		if err != nil {
			return result, err
		}
	}
	if in.Dir2 != "" {
		dir2, err = ParseNodeSortDir(string(in.Dir2))
		if err != nil {
			return result, err
		}
	} else if sort2Key != "" {
		dir2 = NodeSortDesc
	}
	if sort2Key == sortKey {
		sort2Key = ""
		dir2 = ""
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultNodePageLimit
	}
	if limit > maxNodePageLimit {
		limit = maxNodePageLimit
	}
	spec, _ := nodeSortSpecFor(sortKey)

	where, qArgs, err := buildNodeWhere(in.Query, in.GroupBy, in.Group)
	if err != nil {
		return result, err
	}
	baseArgs := make([]any, 0, len(qArgs)+1)
	baseArgs = append(baseArgs, scope.TenantID)
	baseArgs = append(baseArgs, qArgs...)

	var (
		cursor  *nodeCursorValue
		cursor2 *nodeCursorValue
	)
	if in.Cursor != "" {
		decoded, decoded2, err := decodeNodeCursorFull(in.Cursor, sortKey, dir, sort2Key, dir2)
		if err != nil {
			return result, err
		}
		cursor = &decoded
		if sort2Key != "" {
			cursor2 = &decoded2
		}
	}

	var (
		sql  string
		args []any
	)
	if sort2Key == "" {
		sql, args, err = buildNodePageQuery(where, spec, dir, cursor, baseArgs, limit+1)
	} else {
		spec2, _ := nodeSortSpecFor(sort2Key)
		sql, args, err = buildNodeMultiSortPageQuery(where, spec, dir, spec2, dir2, cursor, cursor2, baseArgs, limit+1)
	}
	if err != nil {
		return result, err
	}

	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return result, mapCursorDataError(err)
	}
	defer rows.Close()

	var out []Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return result, err
		}
		out = append(out, *n)
	}
	if err := rows.Err(); err != nil {
		return result, mapCursorDataError(err)
	}
	if len(out) > limit {
		last := out[limit-1]
		var next string
		if sort2Key == "" {
			next, err = encodeNodeCursor(sortKey, dir, last)
		} else {
			next, err = encodeNodeCursorWithSecondary(sortKey, dir, sort2Key, dir2, last)
		}
		if err != nil {
			return result, fmt.Errorf("encode node cursor: %w", err)
		}
		result.NextCursor = next
		out = out[:limit]
	}
	result.Nodes = out

	if in.WithTotal {
		// total stays the q-filtered count: grouping only narrows the page, and
		// the per-group counts come from GroupNodes. Keeping the count
		// independent of the group filter also keeps it stable while a client
		// pages through one group.
		countWhere, countArgs, err := buildNodeWhere(in.Query, "", "")
		if err != nil {
			return NodeSearchResult{}, err
		}
		total, err := r.countNodes(ctx, scope.TenantID, countWhere, countArgs)
		if err != nil {
			return NodeSearchResult{}, err
		}
		result.Total = &total
	}
	return result, nil
}

// NodeGroupCount is one group bucket: the dimension value and the number of
// q-filtered tenant nodes carrying it.
// NodeGroupCount is the neutral DTO (see internal/model).
type NodeGroupCount = model.NodeGroupCount

// NodeGroups is the grouping result for one dimension. Groups are ordered by
// count DESC, then key ASC. Total is the sum of every group count, i.e. the
// q-filtered node total, because each node falls into exactly one bucket.
// NodeGroups is the neutral DTO (see internal/model).
type NodeGroups = model.NodeGroups

// buildNodeGroupQuery builds the real grouping SQL. It is separate so the
// EXPLAIN check exercises exactly the statement GroupNodes runs.
func buildNodeGroupQuery(where, expr string) string {
	return `SELECT ` + expr + ` AS group_key, count(*) AS group_count
	        FROM nodes n
	        WHERE ` + where + `
	        GROUP BY 1
	        ORDER BY group_count DESC, group_key ASC`
}

// GroupNodes counts the q-filtered tenant nodes per value of one dimension.
// The flag:blocked exclusion and the tenant scope are the same as the list, so
// total equals the q-filtered list count.
func (r *NodeRepository) GroupNodes(ctx context.Context, scope TenantScope, q string, groupBy NodeGroupKey) (NodeGroups, error) {
	result := NodeGroups{Groups: []NodeGroupCount{}}
	if err := scope.Validate(); err != nil {
		return result, err
	}
	expr, ok := nodeGroupExpr(groupBy)
	if !ok {
		return result, fmt.Errorf("%w: %q", ErrInvalidGroupBy, groupBy)
	}
	where, qArgs, err := buildNodeWhere(q, "", "")
	if err != nil {
		return result, err
	}
	args := make([]any, 0, len(qArgs)+1)
	args = append(args, scope.TenantID)
	args = append(args, qArgs...)

	rows, err := r.store.pool.Query(ctx, buildNodeGroupQuery(where, expr), args...)
	if err != nil {
		return NodeGroups{}, fmt.Errorf("group nodes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var group NodeGroupCount
		if err := rows.Scan(&group.Key, &group.Count); err != nil {
			return NodeGroups{}, fmt.Errorf("scan node group: %w", err)
		}
		result.Groups = append(result.Groups, group)
		result.Total += group.Count
	}
	if err := rows.Err(); err != nil {
		return NodeGroups{}, fmt.Errorf("node groups: %w", err)
	}
	return result, nil
}

// buildNodePageQuery builds the real page SQL. It is a separate function so
// the deep-pagination EXPLAIN check exercises exactly the statement SearchPage
// runs. fetch is normally limit+1 so the caller can detect another page.
func buildNodePageQuery(where string, spec nodeSortSpec, dir NodeSortDir, cursor *nodeCursorValue, baseArgs []any, fetch int) (string, []any, error) {
	args := append([]any(nil), baseArgs...)
	order := nodeOrderClause(spec, dir)

	if !spec.nullable {
		inner := `SELECT ` + nodeInnerColumns + `
		        FROM nodes n
		        WHERE ` + where
		if cursor != nil {
			predicate, cursorArgs, _, err := nodeCursorPredicate(spec, dir, *cursor, len(args)+1)
			if err != nil {
				return "", nil, err
			}
			inner += ` AND ` + predicate
			args = append(args, cursorArgs...)
		}
		limitParam := len(args) + 1
		args = append(args, fetch)
		inner += fmt.Sprintf(" ORDER BY %s LIMIT $%d", order, limitParam)
		sql := nodeOuterColumns + `
		        FROM (` + inner + `) n` + nodeLateralJoins + `
		        ORDER BY ` + order
		return sql, args, nil
	}

	// Nullable key (last_checked and the P2 metric keys): the non-null block
	// is a row comparison over the index; the NULL tail is a second index scan
	// ordered by id. The wrapper limits both blocks before the LATERAL
	// projections run.
	limitParam := len(args) + 1
	args = append(args, fetch)
	limit := fmt.Sprintf("$%d", limitParam)

	if cursor != nil && cursor.Null {
		idParam := len(args) + 1
		args = append(args, cursor.ID)
		part := fmt.Sprintf(`SELECT %s, 1 AS null_rank
		        FROM nodes n
		        WHERE %s AND %s IS NULL AND n.id %s $%d::uuid
		        ORDER BY %s LIMIT %s`,
			nodeInnerColumns, where, spec.expr, idOperator(dir), idParam, nullablePartOrder(spec, dir), limit)
		wrapped := `SELECT ` + nodeInnerColumns + `, null_rank
		        FROM (` + part + `) n
		        ORDER BY n.null_rank, ` + order + ` LIMIT ` + limit
		sql := nodeOuterColumns + `
		        FROM (` + wrapped + `) n` + nodeLateralJoins + `
		        ORDER BY ` + order
		return sql, args, nil
	}

	nonNull := fmt.Sprintf(`SELECT %s, 0 AS null_rank
	        FROM nodes n
	        WHERE %s AND %s IS NOT NULL`, nodeInnerColumns, where, spec.expr)
	if cursor != nil {
		predicate, cursorArgs, _, err := nodeCursorPredicate(spec, dir, *cursor, len(args)+1)
		if err != nil {
			return "", nil, err
		}
		nonNull += ` AND ` + predicate
		args = append(args, cursorArgs...)
	}
	nonNull += fmt.Sprintf(` ORDER BY %s LIMIT %s`, nullablePartOrder(spec, dir), limit)

	nullTail := fmt.Sprintf(`SELECT %s, 1 AS null_rank
	        FROM nodes n
	        WHERE %s AND %s IS NULL
	        ORDER BY %s LIMIT %s`,
		nodeInnerColumns, where, spec.expr, nullablePartOrder(spec, dir), limit)

	wrapped := `SELECT ` + nodeInnerColumns + `, null_rank
	        FROM ((` + nonNull + `) UNION ALL (` + nullTail + `)) n
	        ORDER BY n.null_rank, ` + order + ` LIMIT ` + limit
	sql := nodeOuterColumns + `
	        FROM (` + wrapped + `) n` + nodeLateralJoins + `
	        ORDER BY ` + order
	return sql, args, nil
}

func idOperator(dir NodeSortDir) string {
	if dir == NodeSortAsc {
		return ">"
	}
	return "<"
}

// nullablePartOrder is the order used inside the nullable-key UNION parts.
// The non-null part contains only non-null keys and the null part only NULL
// keys, so NULL placement is irrelevant to the rows. DESC NULLS FIRST is the
// pathkey produced by scanning the ASC index backwards; the outer merge then
// applies the public DESC NULLS LAST order to the combined page.
func nullablePartOrder(spec nodeSortSpec, dir NodeSortDir) string {
	d := string(dir)
	nulls := " NULLS LAST"
	if dir == NodeSortDesc {
		nulls = " NULLS FIRST"
	}
	return spec.expr + " " + d + nulls + ", n.id " + d
}

func (r *NodeRepository) countNodes(ctx context.Context, tenantID, where string, qArgs []any) (int64, error) {
	args := make([]any, 0, len(qArgs)+1)
	args = append(args, tenantID)
	args = append(args, qArgs...)
	var total int64
	if err := r.store.pool.QueryRow(ctx,
		`SELECT count(*) FROM nodes n WHERE `+where, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("count nodes: %w", err)
	}
	return total, nil
}

// nodeOrderClause always ends with the id tiebreaker. Its direction follows
// the sort direction, which matches a backward index scan for NOT NULL keys
// and the explicit non-null/null split for nullable keys.
//
// NULLS LAST is only emitted for nullable keys. For a NOT NULL key it is a
// semantic no-op, but PostgreSQL does not simplify it away: an ASC index
// scanned backward yields DESC NULLS FIRST, so an explicit "DESC NULLS LAST"
// is not index-orderable and forces a Seq Scan plus top-N Sort. Omitting it
// lets the planner use the ASC index backward for DESC on every NOT NULL key.
func nodeSingleOrderExpr(spec nodeSortSpec, dir NodeSortDir) string {
	d := string(dir)
	if spec.kind == nodeSortEndpoint {
		return `n.server COLLATE "C" ` + d + `, n.port ` + d
	}
	nulls := ""
	if spec.nullable {
		nulls = " NULLS LAST"
	}
	return spec.expr + " " + d + nulls
}

func nodeOrderClause(spec nodeSortSpec, dir NodeSortDir) string {
	return nodeSingleOrderExpr(spec, dir) + ", n.id " + string(dir)
}

// buildNodeMultiSortPageQuery builds keyset-paginated SQL ordered by two sort
// keys plus n.id, supporting mixed directions and NULLS LAST on either key.
func buildNodeMultiSortPageQuery(
	where string,
	spec1 nodeSortSpec,
	dir1 NodeSortDir,
	spec2 nodeSortSpec,
	dir2 NodeSortDir,
	cursor1 *nodeCursorValue,
	cursor2 *nodeCursorValue,
	baseArgs []any,
	fetch int,
) (string, []any, error) {
	args := append([]any(nil), baseArgs...)
	order := nodeSingleOrderExpr(spec1, dir1) + ", " + nodeSingleOrderExpr(spec2, dir2) + ", n.id " + string(dir1)
	inner := `SELECT ` + nodeInnerColumns + `
	        FROM nodes n
	        WHERE ` + where
	if cursor1 != nil {
		if cursor2 == nil {
			return "", nil, fmt.Errorf("%w: missing secondary cursor key", ErrInvalidCursor)
		}
		predicate, cursorArgs, err := nodeMultiCursorPredicate(spec1, dir1, *cursor1, spec2, dir2, *cursor2, len(args)+1)
		if err != nil {
			return "", nil, err
		}
		inner += ` AND ` + predicate
		args = append(args, cursorArgs...)
	}
	limitParam := len(args) + 1
	args = append(args, fetch)
	inner += fmt.Sprintf(" ORDER BY %s LIMIT $%d", order, limitParam)
	sql := nodeOuterColumns + `
	        FROM (` + inner + `) n` + nodeLateralJoins + `
	        ORDER BY ` + order
	return sql, args, nil
}

// NodeStats is the tenant-scoped node health summary. The five outcome
// buckets are mutually exclusive and sum to Total, matching the P0 stats cards:
// pending (never probed) wins over the other buckets, then healthy, then
// unavailable (failed probe or dead/archived), then noConclusion.
// NodeStats is the neutral DTO (see internal/model).
type NodeStats = model.NodeStats

// Stats aggregates all counters in one pass with FILTER clauses over the same
// tenant/query predicate as the list. q follows the record list semantics.
func (r *NodeRepository) Stats(ctx context.Context, scope TenantScope, q string) (NodeStats, error) {
	var stats NodeStats
	if err := scope.Validate(); err != nil {
		return stats, err
	}
	where, qArgs, err := buildNodeWhere(q, "", "")
	if err != nil {
		return stats, err
	}
	args := make([]any, 0, len(qArgs)+1)
	args = append(args, scope.TenantID)
	args = append(args, qArgs...)
	sql := `SELECT
	        count(*),
	        count(*) FILTER (WHERE n.enabled),
	        count(*) FILTER (WHERE n.last_probe_at IS NOT NULL AND n.last_probe_ok IS TRUE),
	        count(*) FILTER (WHERE n.last_probe_at IS NOT NULL AND
	                              (n.last_probe_ok IS FALSE OR
	                               (n.last_probe_ok IS NULL AND n.tier IN ('dead', 'archived')))),
	        count(*) FILTER (WHERE n.last_probe_at IS NULL),
	        count(*) FILTER (WHERE n.last_probe_at IS NOT NULL AND n.last_probe_ok IS NULL AND
	                              n.tier NOT IN ('dead', 'archived')),
	        count(*) FILTER (WHERE n.visibility = 'private'),
	        count(*) FILTER (WHERE n.visibility = 'public')
	    FROM nodes n WHERE ` + where
	if err := r.store.pool.QueryRow(ctx, sql, args...).Scan(
		&stats.Total, &stats.Enabled, &stats.Healthy, &stats.Unavailable,
		&stats.Pending, &stats.NoConclusion, &stats.Private, &stats.Public,
	); err != nil {
		return NodeStats{}, fmt.Errorf("node stats: %w", err)
	}
	return stats, nil
}

// NodeFacetValue is one facet bucket. Count is the number of nodes in the
// current q-filtered tenant set that carry the value.
// NodeFacetValue/NodeFacets are neutral DTOs (see internal/model).
type NodeFacetValue = model.NodeFacetValue
type NodeFacets = model.NodeFacets

// Facets computes the dimension counts. Every dimension, including country,
// comes from one GROUPING SETS pass over a materialized tenant/query filter, so
// nodes is scanned once and each facet's counts sum to the q-filtered total.
// Country buckets on nodeCountryExpr, the same expression as groupBy=country
// and the q=country filter: the maintained metric_country column populated by
// probes, with NULL/empty collapsing into the empty-string unknown bucket.
// country:* tags are not consulted.
func (r *NodeRepository) Facets(ctx context.Context, scope TenantScope, q string) (NodeFacets, error) {
	facets := NodeFacets{
		Protocol:       []NodeFacetValue{},
		TrustClass:     []NodeFacetValue{},
		Tier:           []NodeFacetValue{},
		Visibility:     []NodeFacetValue{},
		Enabled:        []NodeFacetValue{},
		SourceCategory: []NodeFacetValue{},
		Reachability:   []NodeFacetValue{},
		Country:        []NodeFacetValue{},
	}
	if err := scope.Validate(); err != nil {
		return facets, err
	}
	where, qArgs, err := buildNodeWhere(q, "", "")
	if err != nil {
		return facets, err
	}
	args := make([]any, 0, len(qArgs)+1)
	args = append(args, scope.TenantID)
	args = append(args, qArgs...)

	sql := `WITH filtered AS MATERIALIZED (
	            SELECT n.protocol, n.trust_class, n.tier, n.visibility, n.enabled, n.source_category,
	                   ` + nodeCountryExpr + ` AS country,
	                   CASE WHEN n.last_probe_ok IS TRUE THEN 'ok'
	                        WHEN n.last_probe_ok IS FALSE THEN 'failed'
	                        ELSE 'unknown' END AS reachability
	            FROM nodes n
	            WHERE ` + where + `
	        ), dims AS (
	            SELECT
	                CASE
	                    WHEN GROUPING(protocol) = 0 THEN 'protocol'
	                    WHEN GROUPING(trust_class) = 0 THEN 'trustClass'
	                    WHEN GROUPING(tier) = 0 THEN 'tier'
	                    WHEN GROUPING(visibility) = 0 THEN 'visibility'
	                    WHEN GROUPING(enabled) = 0 THEN 'enabled'
	                    WHEN GROUPING(source_category) = 0 THEN 'sourceCategory'
	                    WHEN GROUPING(country) = 0 THEN 'country'
	                    ELSE 'reachability'
	                END AS dimension,
	                CASE
	                    WHEN GROUPING(protocol) = 0 THEN protocol
	                    WHEN GROUPING(trust_class) = 0 THEN trust_class
	                    WHEN GROUPING(tier) = 0 THEN tier
	                    WHEN GROUPING(visibility) = 0 THEN visibility
	                    WHEN GROUPING(enabled) = 0 THEN enabled::text
	                    WHEN GROUPING(source_category) = 0 THEN source_category
	                    WHEN GROUPING(country) = 0 THEN country
	                    ELSE reachability
	                END AS value,
	                count(*) AS count
	            FROM filtered
	            GROUP BY GROUPING SETS (
	                (protocol), (trust_class), (tier), (visibility),
	                (enabled), (source_category), (country), (reachability)
	            )
	        )
	        SELECT dimension, value, count FROM dims
	        ORDER BY dimension, count DESC, value`
	rows, err := r.store.pool.Query(ctx, sql, args...)
	if err != nil {
		return NodeFacets{}, fmt.Errorf("node facets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var dimension, value string
		var count int64
		if err := rows.Scan(&dimension, &value, &count); err != nil {
			return NodeFacets{}, fmt.Errorf("scan node facets: %w", err)
		}
		bucket := NodeFacetValue{Value: value, Count: count}
		switch dimension {
		case "protocol":
			facets.Protocol = append(facets.Protocol, bucket)
		case "trustClass":
			facets.TrustClass = append(facets.TrustClass, bucket)
		case "tier":
			facets.Tier = append(facets.Tier, bucket)
		case "visibility":
			facets.Visibility = append(facets.Visibility, bucket)
		case "enabled":
			facets.Enabled = append(facets.Enabled, bucket)
		case "sourceCategory":
			facets.SourceCategory = append(facets.SourceCategory, bucket)
		case "country":
			facets.Country = append(facets.Country, bucket)
		case "reachability":
			facets.Reachability = append(facets.Reachability, bucket)
		}
	}
	if err := rows.Err(); err != nil {
		return NodeFacets{}, fmt.Errorf("node facets: %w", err)
	}
	return facets, nil
}

// nodeCursorPayload is the opaque cursor body. Key holds the sort-column value
// as JSON and ID is the stable tiebreaker. Sort/Dir make a cursor bound to one
// ordering: reusing it with a different sort or direction returns
// invalid_cursor instead of silently skipping rows.
type nodeCursorPayload struct {
	Sort  string          `json:"s"`
	Dir   string          `json:"d"`
	Key   json.RawMessage `json:"k"`
	Sort2 string          `json:"s2,omitempty"`
	Dir2  string          `json:"d2,omitempty"`
	Key2  json.RawMessage `json:"k2,omitempty"`
	ID    string          `json:"i"`
}

// nodeEndpointCursor is the composite endpoint key body.
type nodeEndpointCursor struct {
	Server string `json:"server"`
	Port   int    `json:"port"`
}

type nodeCursorValue struct {
	Null   bool
	Time   time.Time
	Number string
	Text   string
	Bool   bool
	Rank   int
	Server string
	Port   int
	ID     string
}

func encodeNodeCursorValue(key NodeSortKey, n Node) (json.RawMessage, error) {
	var value any
	switch key {
	case NodeSortLastSeen:
		value = n.LastSeenAt.UTC().Format(time.RFC3339Nano)
	case NodeSortScore:
		// numeric(5,2) round-trips exactly through the shortest float form.
		value = strconv.FormatFloat(n.Score, 'f', -1, 64)
	case NodeSortTier:
		value = tierRankOf(n.Tier)
	case NodeSortTrust:
		value = n.TrustClass
	case NodeSortProtocol:
		value = n.Protocol
	case NodeSortName:
		value = n.SortName
	case NodeSortEnabled:
		value = n.Enabled
	case NodeSortReachability:
		value = reachabilityRankOf(n.LastProbeOK)
	case NodeSortLastChecked:
		if n.LastCheckedAt != nil {
			value = n.LastCheckedAt.UTC().Format(time.RFC3339Nano)
		}
	case NodeSortSourceCategory:
		value = n.SourceCategory
	case NodeSortEndpoint:
		value = nodeEndpointCursor{Server: n.Server, Port: n.Port}
	case NodeSortLatency:
		if n.LastLatencyMS != nil {
			value = strconv.Itoa(*n.LastLatencyMS)
		}
	case NodeSortThroughput:
		if n.LastThroughputBPS != nil {
			value = strconv.FormatInt(*n.LastThroughputBPS, 10)
		}
	case NodeSortCountry:
		if n.LastCountry != "" {
			value = n.LastCountry
		}
	case NodeSortUnlock:
		if n.MetricUnlockRank != nil {
			value = *n.MetricUnlockRank
		}
	case NodeSortUnlockCount:
		if n.MetricUnlockGranted != nil {
			value = strconv.Itoa(*n.MetricUnlockGranted)
		}
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidSort, key)
	}
	return json.Marshal(value)
}

func encodeNodeCursor(key NodeSortKey, dir NodeSortDir, n Node) (string, error) {
	keyJSON, err := encodeNodeCursorValue(key, n)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(nodeCursorPayload{
		Sort: string(key),
		Dir:  string(dir),
		Key:  keyJSON,
		ID:   n.ID,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func encodeNodeCursorWithSecondary(key NodeSortKey, dir NodeSortDir, key2 NodeSortKey, dir2 NodeSortDir, n Node) (string, error) {
	keyJSON, err := encodeNodeCursorValue(key, n)
	if err != nil {
		return "", err
	}
	key2JSON, err := encodeNodeCursorValue(key2, n)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(nodeCursorPayload{
		Sort:  string(key),
		Dir:   string(dir),
		Key:   keyJSON,
		Sort2: string(key2),
		Dir2:  string(dir2),
		Key2:  key2JSON,
		ID:    n.ID,
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// canonicalDecimal is the only numeric cursor form accepted. Hexadecimal
// floats, exponents, NaN and Inf are rejected before PostgreSQL sees them.
var canonicalDecimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

func decodeNodeCursor(cursor string, key NodeSortKey, dir NodeSortDir) (nodeCursorValue, error) {
	primary, _, err := decodeNodeCursorFull(cursor, key, dir, "", "")
	return primary, err
}

func decodeNodeCursorFull(cursor string, key NodeSortKey, dir NodeSortDir, key2 NodeSortKey, dir2 NodeSortDir) (nodeCursorValue, nodeCursorValue, error) {
	var primary, secondary nodeCursorValue
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return primary, secondary, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	// Cursors issued before D-049 were base64("<RFC3339Nano>|<uuid>") and only
	// carry the default last_seen DESC ordering. Accept them there and reject
	// them for every other sort key.
	if len(raw) > 0 && raw[0] != '{' {
		if key != NodeSortLastSeen || dir != NodeSortDesc || key2 != "" {
			return primary, secondary, fmt.Errorf("%w: cursor does not match sort %q %q", ErrInvalidCursor, key, dir)
		}
		t, id, err := decodeCursor(cursor)
		if err != nil {
			return primary, secondary, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
		}
		return nodeCursorValue{Time: t, ID: id}, secondary, nil
	}
	var payload nodeCursorPayload
	if err := decodeStrictJSON(raw, &payload); err != nil {
		return primary, secondary, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	if payload.Sort != string(key) || payload.Dir != string(dir) {
		return primary, secondary, fmt.Errorf("%w: cursor does not match sort %q %q", ErrInvalidCursor, key, dir)
	}
	if payload.Sort2 != string(key2) || (key2 != "" && payload.Dir2 != string(dir2)) || (key2 == "" && (payload.Dir2 != "" || len(payload.Key2) > 0)) {
		return primary, secondary, fmt.Errorf("%w: cursor does not match secondary sort %q %q", ErrInvalidCursor, key2, dir2)
	}
	parsedID, err := uuid.Parse(payload.ID)
	if err != nil || parsedID.String() != payload.ID {
		return primary, secondary, fmt.Errorf("%w: invalid id", ErrInvalidCursor)
	}
	primary, err = decodeCursorKeyValue(key, payload.Key)
	if err != nil {
		return primary, secondary, err
	}
	primary.ID = parsedID.String()
	if key2 != "" {
		secondary, err = decodeCursorKeyValue(key2, payload.Key2)
		if err != nil {
			return primary, secondary, err
		}
		secondary.ID = parsedID.String()
	}
	return primary, secondary, nil
}

func decodeCursorKeyValue(key NodeSortKey, rawKey json.RawMessage) (nodeCursorValue, error) {
	var value nodeCursorValue
	trimmedKey := bytes.TrimSpace(rawKey)
	if len(trimmedKey) == 0 || bytes.Equal(trimmedKey, []byte("null")) {
		spec, _ := nodeSortSpecFor(key)
		if !spec.nullable {
			return value, fmt.Errorf("%w: null key for non-nullable sort", ErrInvalidCursor)
		}
		value.Null = true
		return value, nil
	}
	spec, _ := nodeSortSpecFor(key)
	switch spec.kind {
	case nodeSortTime:
		var text string
		if err := decodeStrictJSON(rawKey, &text); err != nil {
			return value, fmt.Errorf("%w: invalid time key", ErrInvalidCursor)
		}
		t, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return value, fmt.Errorf("%w: invalid time key", ErrInvalidCursor)
		}
		value.Time = t
	case nodeSortNumeric:
		var text string
		if err := decodeStrictJSON(rawKey, &text); err != nil {
			return value, fmt.Errorf("%w: invalid numeric key", ErrInvalidCursor)
		}
		if !validNumericCursorKey(text) {
			return value, fmt.Errorf("%w: invalid numeric key", ErrInvalidCursor)
		}
		value.Number = text
	case nodeSortText:
		var text string
		if err := decodeStrictJSON(rawKey, &text); err != nil {
			return value, fmt.Errorf("%w: invalid text key", ErrInvalidCursor)
		}
		if !validCursorText(text) {
			return value, fmt.Errorf("%w: invalid text key", ErrInvalidCursor)
		}
		value.Text = text
	case nodeSortBool:
		var b bool
		if err := decodeStrictJSON(rawKey, &b); err != nil {
			return value, fmt.Errorf("%w: invalid boolean key", ErrInvalidCursor)
		}
		value.Bool = b
	case nodeSortRank:
		var rank int
		if err := decodeStrictJSON(rawKey, &rank); err != nil {
			return value, fmt.Errorf("%w: invalid rank key", ErrInvalidCursor)
		}
		maxRank := 6
		switch key {
		case NodeSortReachability, NodeSortUnlock:
			maxRank = 2
		}
		if rank < 0 || rank > maxRank {
			return value, fmt.Errorf("%w: invalid rank key", ErrInvalidCursor)
		}
		value.Rank = rank
	case nodeSortEndpoint:
		var endpoint nodeEndpointCursor
		if err := decodeStrictJSON(rawKey, &endpoint); err != nil {
			return value, fmt.Errorf("%w: invalid endpoint key", ErrInvalidCursor)
		}
		if !validCursorText(endpoint.Server) || endpoint.Port < 1 || endpoint.Port > 65535 {
			return value, fmt.Errorf("%w: invalid endpoint key", ErrInvalidCursor)
		}
		value.Server = endpoint.Server
		value.Port = endpoint.Port
	}
	return value, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing cursor data")
	}
	return nil
}

func validNumericCursorKey(text string) bool {
	if !canonicalDecimal.MatchString(text) {
		return false
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	// ParseFloat silently underflows to zero; reject any value that had a
	// non-zero digit but rounded to 0.
	if f == 0 && strings.ContainsAny(text, "123456789") {
		return false
	}
	return true
}

// validCursorText accepts every value PostgreSQL text can store. NUL is the
// only byte text columns reject, so it is the only key the server could not
// have issued; ingest does not strip other control characters (a newline in a
// source name is valid text), so the decoder must accept them to round-trip
// its own cursors.
func validCursorText(text string) bool {
	return !strings.ContainsRune(text, 0)
}

func cursorScalarArgAndCast(spec nodeSortSpec, cursor nodeCursorValue) (any, string, error) {
	switch spec.kind {
	case nodeSortTime:
		return cursor.Time, "timestamptz", nil
	case nodeSortNumeric:
		cast := "numeric"
		if spec.cast != "" {
			cast = spec.cast
		}
		return cursor.Number, cast, nil
	case nodeSortText:
		return cursor.Text, "text", nil
	case nodeSortBool:
		return cursor.Bool, "boolean", nil
	case nodeSortRank:
		return cursor.Rank, "int", nil
	default:
		return nil, "", fmt.Errorf("%w: unsupported sort kind", ErrInvalidSort)
	}
}

func nodeKeyComparisonParts(spec nodeSortSpec, dir NodeSortDir, cursor nodeCursorValue, nextParam int) (hasAfter bool, afterSQL, eqSQL string, args []any, outParam int, err error) {
	op := idOperator(dir)
	if cursor.Null {
		if !spec.nullable {
			return false, "", "", nil, nextParam, fmt.Errorf("%w: null key for non-nullable sort", ErrInvalidCursor)
		}
		return false, "", spec.expr + " IS NULL", nil, nextParam, nil
	}
	if spec.kind == nodeSortEndpoint {
		p1 := fmt.Sprintf("$%d::text", nextParam)
		p2 := fmt.Sprintf("$%d::int", nextParam+1)
		return true,
			fmt.Sprintf(`(n.server COLLATE "C", n.port) %s (%s, %s)`, op, p1, p2),
			fmt.Sprintf(`(n.server COLLATE "C" = %s AND n.port = %s)`, p1, p2),
			[]any{cursor.Server, cursor.Port},
			nextParam + 2,
			nil
	}
	value, cast, err := cursorScalarArgAndCast(spec, cursor)
	if err != nil {
		return false, "", "", nil, nextParam, err
	}
	p1 := fmt.Sprintf("$%d::%s", nextParam, cast)
	if spec.nullable {
		return true,
			fmt.Sprintf("((%s IS NOT NULL AND %s %s %s) OR %s IS NULL)", spec.expr, spec.expr, op, p1, spec.expr),
			fmt.Sprintf("(%s IS NOT NULL AND %s = %s)", spec.expr, spec.expr, p1),
			[]any{value},
			nextParam + 1,
			nil
	}
	return true,
		fmt.Sprintf("%s %s %s", spec.expr, op, p1),
		fmt.Sprintf("%s = %s", spec.expr, p1),
		[]any{value},
		nextParam + 1,
		nil
}

func nodeMultiCursorPredicate(
	spec1 nodeSortSpec,
	dir1 NodeSortDir,
	cursor1 nodeCursorValue,
	spec2 nodeSortSpec,
	dir2 NodeSortDir,
	cursor2 nodeCursorValue,
	nextParam int,
) (string, []any, error) {
	hasAfter1, after1, eq1, args1, p, err := nodeKeyComparisonParts(spec1, dir1, cursor1, nextParam)
	if err != nil {
		return "", nil, err
	}
	hasAfter2, after2, eq2, args2, p, err := nodeKeyComparisonParts(spec2, dir2, cursor2, p)
	if err != nil {
		return "", nil, err
	}
	args := make([]any, 0, len(args1)+len(args2)+1)
	args = append(args, args1...)
	args = append(args, args2...)
	args = append(args, cursor1.ID)
	idPred := fmt.Sprintf("n.id %s $%d::uuid", idOperator(dir1), p)

	tail := fmt.Sprintf("(%s AND %s)", eq2, idPred)
	if hasAfter2 {
		tail = fmt.Sprintf("(%s OR %s)", after2, tail)
	}
	pred := fmt.Sprintf("(%s AND %s)", eq1, tail)
	if hasAfter1 {
		pred = fmt.Sprintf("(%s OR %s)", after1, pred)
	}
	return pred, args, nil
}

// nodeCursorPredicate returns the keyset row comparison for one page.
func nodeCursorPredicate(spec nodeSortSpec, dir NodeSortDir, cursor nodeCursorValue, nextParam int) (string, []any, int, error) {
	op := idOperator(dir)
	if cursor.Null {
		if !spec.nullable {
			return "", nil, nextParam, fmt.Errorf("%w: null key for non-nullable sort", ErrInvalidCursor)
		}
		predicate := fmt.Sprintf("(%s IS NULL AND n.id %s $%d::uuid)", spec.expr, op, nextParam)
		return predicate, []any{cursor.ID}, nextParam + 1, nil
	}

	if spec.kind == nodeSortEndpoint {
		serverParam := nextParam
		portParam := nextParam + 1
		idParam := nextParam + 2
		predicate := fmt.Sprintf(`(n.server COLLATE "C", n.port, n.id) %s ($%d::text, $%d::int, $%d::uuid)`,
			op, serverParam, portParam, idParam)
		return predicate, []any{cursor.Server, cursor.Port, cursor.ID}, nextParam + 3, nil
	}

	value, cast, err := cursorScalarArgAndCast(spec, cursor)
	if err != nil {
		return "", nil, nextParam, err
	}
	keyParam := nextParam
	idParam := nextParam + 1
	predicate := fmt.Sprintf("(%s, n.id) %s ($%d::%s, $%d::uuid)", spec.expr, op, keyParam, cast, idParam)
	return predicate, []any{value, cursor.ID}, nextParam + 2, nil
}

// mapCursorDataError converts PostgreSQL class-22 (data exception) failures
// into ErrInvalidCursor. A forged timestamp or numeric that slipped past the
// decoder's own validation then still yields 400 rather than 500.
func mapCursorDataError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") {
		return fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	return err
}
