package query

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type tokenKind int

const (
	tokTerm tokenKind = iota
	tokAnd
	tokOr
	tokNot
	tokLParen
	tokRParen
	tokEOF
)

type token struct {
	kind tokenKind
	text string
}

func lex(input string) []token {
	var out []token
	for i := 0; i < len(input); {
		r, size := utf8.DecodeRuneInString(input[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		switch r {
		case '(':
			out = append(out, token{kind: tokLParen, text: "("})
			i += size
		case ')':
			out = append(out, token{kind: tokRParen, text: ")"})
			i += size
		default:
			start := i
			for i < len(input) {
				r, size = utf8.DecodeRuneInString(input[i:])
				if unicode.IsSpace(r) || r == '(' || r == ')' {
					break
				}
				i += size
			}
			word := input[start:i]
			switch strings.ToUpper(word) {
			case "AND":
				out = append(out, token{kind: tokAnd, text: word})
			case "OR":
				out = append(out, token{kind: tokOr, text: word})
			case "NOT":
				out = append(out, token{kind: tokNot, text: word})
			default:
				out = append(out, token{kind: tokTerm, text: word})
			}
		}
	}
	out = append(out, token{kind: tokEOF})
	return out
}

type parser struct {
	tokens []token
	pos    int
}

func (p *parser) peek() token {
	return p.tokens[p.pos]
}

func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) parseOr() (expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: "OR", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: "AND", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (expr, error) {
	if p.peek().kind == tokNot {
		p.next()
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &notExpr{inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (expr, error) {
	switch t := p.next(); t.kind {
	case tokTerm:
		return termExpr(t.text), nil
	case tokLParen:
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.next().kind != tokRParen {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		return inner, nil
	default:
		return nil, fmt.Errorf("unexpected token %q", t.text)
	}
}

type expr interface {
	sql(*builder) (string, error)
}

type termExpr string

type notExpr struct {
	inner expr
}

type binaryExpr struct {
	op          string
	left, right expr
}

type builder struct {
	args []any
	next int
}

func (b *builder) arg(v any) string {
	placeholder := fmt.Sprintf("$%d", b.next)
	b.next++
	b.args = append(b.args, v)
	return placeholder
}

// rangeKind selects how a reserved range namespace is compiled. Numeric
// columns take a non-negative decimal integer bounded by the SQL column type;
// time columns accept a relative duration or an absolute timestamp.
type rangeKind int

const (
	rangeInt rangeKind = iota
	rangeBigInt
	rangeNumeric
	rangeTimestamp
)

// rangeField is one reserved range namespace and its node column.
type rangeField struct {
	column string
	kind   rangeKind
}

// rangeFields reserves these namespaces for numeric/time comparisons. They no
// longer fall through to the tag_keys lookup, so a query like score:>=80 always
// means the maintained column rather than a tag named "score".
var rangeFields = map[string]rangeField{
	"latency":      {column: "n.metric_latency_ms", kind: rangeInt},
	"throughput":   {column: "n.metric_throughput_bps", kind: rangeBigInt},
	"score":        {column: "n.score", kind: rangeNumeric},
	"unlock_count": {column: "n.metric_unlock_granted", kind: rangeInt},
	"fraud_score":  {column: "n.metric_fraud_score", kind: rangeInt},
	"last_seen":    {column: "n.last_seen_at", kind: rangeTimestamp},
	"last_checked": {column: "n.last_checked_at", kind: rangeTimestamp},
}

func rangeCast(kind rangeKind) string {
	switch kind {
	case rangeInt:
		return "int"
	case rangeBigInt:
		return "bigint"
	case rangeNumeric:
		return "numeric"
	default:
		return "timestamptz"
	}
}

func rangeExample(ns string, kind rangeKind) string {
	if kind == rangeTimestamp {
		return ns + ":>7d"
	}
	return ns + ":>100"
}

// splitComparison splits a leading comparison operator from a range value.
// Operators are matched longest first so ">=1" is not read as ">" followed by
// "=1". The value itself is never interpreted as SQL text.
func splitComparison(value string) (op, rest string, ok bool) {
	for _, candidate := range []string{">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(value, candidate) {
			return candidate, value[len(candidate):], true
		}
	}
	return "", value, false
}

// parseRangeInteger accepts only plain non-negative decimal digits. A leading
// sign, fraction, exponent, whitespace or any other character is rejected so
// the value can never be confused with SQL syntax. Values above the column
// type's maximum are rejected too: letting PostgreSQL cast them would raise a
// class-22 error and surface as a 500 instead of invalid_query.
func parseRangeInteger(ns, raw string, kind rangeKind) (int64, error) {
	if raw == "" {
		return 0, fmt.Errorf("%s expects a decimal integer value", ns)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("%s expects a non-negative decimal integer, got %q", ns, raw)
		}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s value %q is out of range", ns, raw)
	}
	if kind == rangeInt && n > math.MaxInt32 {
		return 0, fmt.Errorf("%s value %q is out of range", ns, raw)
	}
	return n, nil
}

var relativeRangeDuration = regexp.MustCompile(`^([0-9]+)([mhdw])$`)

// parseRangeDuration converts 30m/24h/7d/2w to a duration. The result is
// bounded by time.Duration, which keeps the following interval arithmetic well
// inside PostgreSQL's interval range.
func parseRangeDuration(ns, raw string) (time.Duration, error) {
	m := relativeRangeDuration.FindStringSubmatch(raw)
	if m == nil {
		return 0, fmt.Errorf("%s expects a relative duration (30m, 24h, 7d, 2w), got %q", ns, raw)
	}
	count, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s duration %q is out of range", ns, raw)
	}
	var unit time.Duration
	switch m[2] {
	case "m":
		unit = time.Minute
	case "h":
		unit = time.Hour
	case "d":
		unit = 24 * time.Hour
	case "w":
		unit = 7 * 24 * time.Hour
	}
	if count > int64(math.MaxInt64)/int64(unit) {
		return 0, fmt.Errorf("%s duration %q is out of range", ns, raw)
	}
	return time.Duration(count) * unit, nil
}

// parseRangeTime resolves a relative duration or an absolute date/RFC3339
// timestamp. The relative form is translated to an interval applied to now()
// at execution time, so a long-lived prepared statement still means "the last
// 24 hours" when it runs, not when it was compiled.
func parseRangeTime(ns, raw string) (time.Duration, time.Time, bool, error) {
	if relativeRangeDuration.MatchString(raw) {
		d, err := parseRangeDuration(ns, raw)
		if err != nil {
			return 0, time.Time{}, false, err
		}
		return d, time.Time{}, true, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return 0, t, false, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return 0, t, false, nil
	}
	return 0, time.Time{}, false, fmt.Errorf(
		"%s expects a relative duration (30m, 24h, 7d, 2w), an absolute date (2026-01-01) or an RFC3339 timestamp, got %q",
		ns, raw)
}

// rangePredicate compiles one reserved-namespace comparison. Every value is
// passed through builder.arg; only the operator and the fixed column/cast are
// interpolated.
func rangePredicate(ns string, field rangeField, value string, b *builder) (string, error) {
	op, raw, ok := splitComparison(value)
	if !ok {
		return "", fmt.Errorf("%s expects a comparison operator (>, >=, <, <=, =), e.g. %s",
			ns, rangeExample(ns, field.kind))
	}
	if raw == "" {
		return "", fmt.Errorf("%s: missing value after %q", ns, op)
	}
	if field.kind == rangeTimestamp {
		d, absolute, relative, err := parseRangeTime(ns, raw)
		if err != nil {
			return "", err
		}
		if relative {
			return field.column + " " + op + " (now() - " + b.arg(d) + "::interval)", nil
		}
		return field.column + " " + op + " " + b.arg(absolute) + "::timestamptz", nil
	}
	n, err := parseRangeInteger(ns, raw, field.kind)
	if err != nil {
		return "", err
	}
	var arg any = n
	if field.kind == rangeInt {
		// Pass int32 so pgx binds the same type as the ::int cast.
		arg = int32(n)
	}
	return field.column + " " + op + " " + b.arg(arg) + "::" + rangeCast(field.kind), nil
}

func (t termExpr) sql(b *builder) (string, error) {
	s := string(t)
	if ns, value, ok := strings.Cut(s, ":"); ok {
		ns = strings.ToLower(ns)
		if field, ok := rangeFields[ns]; ok {
			return rangePredicate(ns, field, value, b)
		}
		if value == "" {
			return "", fmt.Errorf("empty value in %q", s)
		}
		switch ns {
		case "id":
			parts := strings.Split(value, ",")
			if len(parts) > 500 {
				return "", fmt.Errorf("id supports at most 500 UUIDs")
			}
			if len(parts) == 1 {
				nodeID, err := uuid.Parse(strings.TrimSpace(parts[0]))
				if err != nil {
					return "", fmt.Errorf("id expects a UUID: %w", err)
				}
				return "n.id = " + b.arg(nodeID) + "::uuid", nil
			}
			ids := make([]string, 0, len(parts))
			for _, raw := range parts {
				trimmed := strings.TrimSpace(raw)
				if trimmed == "" {
					continue
				}
				nodeID, err := uuid.Parse(trimmed)
				if err != nil {
					return "", fmt.Errorf("id expects UUIDs: %w", err)
				}
				ids = append(ids, nodeID.String())
			}
			if len(ids) == 0 {
				return "", fmt.Errorf("id expects at least one UUID")
			}
			return "n.id = ANY(" + b.arg(ids) + "::uuid[])", nil
		case "proto", "protocol":
			return "n.protocol = " + b.arg(strings.ToLower(value)), nil
		case "vis", "visibility":
			return "n.visibility = " + b.arg(strings.ToLower(value)), nil
		case "trust":
			return "n.trust_class = " + b.arg(strings.ToUpper(value)), nil
		case "tier":
			return "n.tier = " + b.arg(strings.ToLower(value)), nil
		case "enabled":
			v, err := strconv.ParseBool(value)
			if err != nil {
				return "", fmt.Errorf("enabled expects true or false: %w", err)
			}
			return "n.enabled = " + b.arg(v), nil
		case "src", "source":
			sourceID, err := uuid.Parse(value)
			if err != nil {
				return "", fmt.Errorf("src expects a UUID: %w", err)
			}
			return "EXISTS (SELECT 1 FROM sightings s WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active AND s.source_id = " + b.arg(sourceID) + "::uuid)", nil
		case "group", "nodegroup":
			groupID, err := uuid.Parse(value)
			if err != nil {
				return "", fmt.Errorf("group expects a UUID: %w", err)
			}
			return "EXISTS (SELECT 1 FROM node_group_members gm WHERE gm.tenant_id = n.tenant_id AND gm.node_id = n.id AND gm.group_id = " + b.arg(groupID) + "::uuid)", nil
		case "tag":
			// `tag:namespace:value` is the explicit form; plain `namespace:value`
			// still falls through to the generic tag lookup below.
			tagNS, tagValue, ok := strings.Cut(value, ":")
			if !ok || strings.TrimSpace(tagNS) == "" || strings.TrimSpace(tagValue) == "" {
				return "", fmt.Errorf("tag expects namespace:value, got %q", s)
			}
			return "n.tag_keys @> ARRAY[" + b.arg(strings.TrimSpace(tagNS)+":"+strings.TrimSpace(tagValue)) + "]", nil
		case "srccat", "sourcecategory":
			category := strings.ToLower(value)
			switch category {
			case "paid_subscription", "public_free", "wild", "transparent", "unclassified":
			default:
				return "", fmt.Errorf("srccat expects paid_subscription, public_free, wild, transparent or unclassified")
			}
			return "n.source_category = " + b.arg(category), nil
		case "probe", "reachability":
			switch strings.ToLower(value) {
			case "ok":
				return "n.last_probe_ok IS TRUE", nil
			case "failed":
				return "n.last_probe_ok IS FALSE", nil
			case "unknown":
				return "n.last_probe_ok IS NULL", nil
			default:
				return "", fmt.Errorf("probe expects ok, failed or unknown")
			}
		case "country":
			// Country is a measured node attribute, not a tag: it matches the
			// same maintained metric_country expression the groups endpoint
			// buckets on (UPPER(COALESCE(NULLIF(TRIM(metric_country), ''), ''))),
			// so q, grouping and facets always agree. country:* tags no longer
			// participate in filtering. ISO codes are case-insensitive, and
			// the UI lowercases country filter tokens, so compare uppercased.
			return "UPPER(COALESCE(NULLIF(TRIM(n.metric_country), ''), '')) = UPPER(" + b.arg(value) + ")", nil
		default:
			return "n.tag_keys @> ARRAY[" + b.arg(ns+":"+value) + "]", nil
		}
	}
	pattern := "%" + strings.ReplaceAll(s, "*", "%") + "%"
	p := b.arg(pattern)
	return "(COALESCE(n.display_name, '') ILIKE " + p + " OR COALESCE(n.alias, '') ILIKE " + p + " OR COALESCE(n.note, '') ILIKE " + p + " OR COALESCE(n.server, '') ILIKE " + p + " OR EXISTS (SELECT 1 FROM sightings s WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active AND s.name_in_source ILIKE " + p + "))", nil
}

func (e *notExpr) sql(b *builder) (string, error) {
	inner, err := e.inner.sql(b)
	if err != nil {
		return "", err
	}
	return "NOT (" + inner + ")", nil
}

func (e *binaryExpr) sql(b *builder) (string, error) {
	left, err := e.left.sql(b)
	if err != nil {
		return "", err
	}
	right, err := e.right.sql(b)
	if err != nil {
		return "", err
	}
	return "(" + left + " " + e.op + " " + right + ")", nil
}

// Build compiles a query expression to a SQL predicate over the `nodes n`
// alias. The caller supplies the first placeholder number; all values are
// parameterized.
func Build(input string, startParam int) (string, []any, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "TRUE", nil, nil
	}
	// NUL is not representable in a PostgreSQL text value, and invalid UTF-8
	// would be rejected by the server encoding check, so a query carrying
	// either can never match anything. Reject both during compilation so
	// callers return a 400 instead of surfacing a database encoding error.
	if !utf8.ValidString(input) {
		return "", nil, fmt.Errorf("query is not valid UTF-8")
	}
	if strings.IndexByte(input, 0) >= 0 {
		return "", nil, fmt.Errorf("query contains a NUL byte")
	}
	p := &parser{tokens: lex(input)}
	ast, err := p.parseOr()
	if err != nil {
		return "", nil, err
	}
	if p.peek().kind != tokEOF {
		return "", nil, fmt.Errorf("unexpected token %q", p.peek().text)
	}
	b := &builder{next: startParam}
	sql, err := ast.sql(b)
	if err != nil {
		return "", nil, err
	}
	return sql, b.args, nil
}
