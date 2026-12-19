package query

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBuild(t *testing.T) {
	cases := []struct {
		input string
		sql   string
		args  []any
	}{
		{"", "TRUE", nil},
		{"proto:vless", "n.protocol = $2", []any{"vless"}},
		{"tag:role:landing", "n.tag_keys @> ARRAY[$2]", []any{"role:landing"}},
		{"role:landing", "n.tag_keys @> ARRAY[$2]", []any{"role:landing"}},
		{"vis:private", "n.visibility = $2", []any{"private"}},
		{"trust:T1", "n.trust_class = $2", []any{"T1"}},
		{"enabled:true", "n.enabled = $2", []any{true}},
		{"src:11111111-1111-1111-1111-111111111111", "EXISTS (SELECT 1 FROM sightings s WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active AND s.source_id = $2::uuid)", []any{uuid.MustParse("11111111-1111-1111-1111-111111111111")}},
		{"group:22222222-2222-2222-2222-222222222222", "EXISTS (SELECT 1 FROM node_group_members gm WHERE gm.tenant_id = n.tenant_id AND gm.node_id = n.id AND gm.group_id = $2::uuid)", []any{uuid.MustParse("22222222-2222-2222-2222-222222222222")}},
		{"srccat:paid_subscription", "n.source_category = $2", []any{"paid_subscription"}},
		{"sourcecategory:public_free", "n.source_category = $2", []any{"public_free"}},
		{"srccat:wild AND proto:vless", "(n.source_category = $2 AND n.protocol = $3)", []any{"wild", "vless"}},
		{"srccat:transparent", "n.source_category = $2", []any{"transparent"}},
		{"SRCCAT:Transparent", "n.source_category = $2", []any{"transparent"}},
		{"probe:ok", "n.last_probe_ok IS TRUE", nil},
		{"PROBE:FAILED", "n.last_probe_ok IS FALSE", nil},
		{"reachability:unknown", "n.last_probe_ok IS NULL", nil},
		{"country:jp", "UPPER(COALESCE(NULLIF(TRIM(n.metric_country), ''), '')) = UPPER($2)", []any{"jp"}},
		{"COUNTRY:JP", "UPPER(COALESCE(NULLIF(TRIM(n.metric_country), ''), '')) = UPPER($2)", []any{"JP"}},
		{"proto:vless AND NOT vis:private", "(n.protocol = $2 AND NOT (n.visibility = $3))", []any{"vless", "private"}},
		{"proto:vless OR proto:vmess", "(n.protocol = $2 OR n.protocol = $3)", []any{"vless", "vmess"}},
		{"(proto:vless OR proto:vmess) AND tier:probation", "((n.protocol = $2 OR n.protocol = $3) AND n.tier = $4)", []any{"vless", "vmess", "probation"}},
		{"latency:>200", "n.metric_latency_ms > $2::int", []any{int32(200)}},
		{"LATENCY:<=100", "n.metric_latency_ms <= $2::int", []any{int32(100)}},
		{"latency:=0", "n.metric_latency_ms = $2::int", []any{int32(0)}},
		{"throughput:<1000000", "n.metric_throughput_bps < $2::bigint", []any{int64(1000000)}},
		{"score:>=80", "n.score >= $2::numeric", []any{int64(80)}},
		{"unlock_count:=3", "n.metric_unlock_granted = $2::int", []any{int32(3)}},
		{"last_seen:>7d", "n.last_seen_at > (now() - $2::interval)", []any{7 * 24 * time.Hour}},
		{"last_checked:<24h", "n.last_checked_at < (now() - $2::interval)", []any{24 * time.Hour}},
		{"last_seen:>=30m", "n.last_seen_at >= (now() - $2::interval)", []any{30 * time.Minute}},
		{"last_checked:<2w", "n.last_checked_at < (now() - $2::interval)", []any{14 * 24 * time.Hour}},
		{"last_seen:>2026-01-01", "n.last_seen_at > $2::timestamptz", []any{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{"last_checked:<=2026-12-01T10:30:00+08:00", "n.last_checked_at <= $2::timestamptz",
			[]any{mustParseRFC3339(t, "2026-12-01T10:30:00+08:00")}},
		{"latency:>50 AND score:>=80", "(n.metric_latency_ms > $2::int AND n.score >= $3::numeric)", []any{int32(50), int64(80)}},
		{"last_seen:>7d OR latency:=10", "(n.last_seen_at > (now() - $2::interval) OR n.metric_latency_ms = $3::int)",
			[]any{7 * 24 * time.Hour, int32(10)}},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			sql, args, err := Build(tc.input, 2)
			if err != nil {
				t.Fatal(err)
			}
			if sql != tc.sql {
				t.Fatalf("sql = %q, want %q", sql, tc.sql)
			}
			if !reflect.DeepEqual(args, tc.args) {
				t.Fatalf("args = %#v, want %#v", args, tc.args)
			}
		})
	}
}

func TestBuildInvalid(t *testing.T) {
	cases := []string{"proto:", "enabled:maybe", "src:abc", "srccat:paid", "sourcecategory:PAID", "probe:bad", "reachability:due", "country:", "(proto:vless", "AND proto:vless"}
	for _, input := range cases {
		if _, _, err := Build(input, 2); err == nil {
			t.Errorf("expected error for %q", input)
		}
	}
}

func TestBareTerm(t *testing.T) {
	sql, args, err := Build("jp*", 2)
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := "(COALESCE(n.display_name, '') ILIKE $2 OR COALESCE(n.alias, '') ILIKE $2 OR COALESCE(n.note, '') ILIKE $2 OR COALESCE(n.server, '') ILIKE $2 OR EXISTS (SELECT 1 FROM sightings s WHERE s.tenant_id = n.tenant_id AND s.node_id = n.id AND s.active AND s.name_in_source ILIKE $2))"
	if sql != wantSQL {
		t.Fatalf("sql = %q", sql)
	}
	if len(args) != 1 || args[0] != "%jp%%" {
		t.Fatalf("args = %#v", args)
	}
}

func mustParseRFC3339(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse %q: %v", value, err)
	}
	return parsed
}

// TestBuildRangeFilterRejectsBadValues pins the numeric/time grammar: these
// inputs must fail compilation (and therefore reach the API as 400
// invalid_query), never reach PostgreSQL as a cast error.
func TestBuildRangeFilterRejectsBadValues(t *testing.T) {
	cases := []string{
		// Missing operator.
		"latency:200", "score:80", "last_seen:7d", "latency:",
		// Missing value after a valid operator.
		"latency:>", "score:>=", "last_seen:<", "last_checked:=",
		// Negative, fractional, signed, exponent and non-decimal numbers.
		"latency:>-1", "latency:>=+5", "score:=8.5", "score:>=8.5",
		"latency:>1e3", "latency:>0x10", "throughput:> 100",
		// int32 and int64 overflow.
		"latency:>2147483648", "unlock_count:>=2147483648",
		"throughput:>9223372036854775808", "score:>9223372036854775808",
		"throughput:>999999999999999999999999999999",
		// Invalid or overflowing durations.
		"last_seen:>7", "last_seen:>7y", "last_seen:>7D", "last_seen:>-7d",
		"last_seen:>1.5h", "last_seen:>999999999999999999999d",
		"last_seen:>2562048h",
		// Invalid absolute times.
		"last_seen:>2026-13-01", "last_seen:>2026-01-01T25:00:00Z",
		"last_seen:>2026-01-01 00:00:00", "last_checked:<yesterday",
		// Tag query injection attempts: quotes, semicolons and comments are
		// never valid integers/durations/timestamps.
		`latency:>200;DROP TABLE nodes`, `latency:>200'--`,
		`score:>=80' OR '1'='1`, `last_seen:>24h; SELECT pg_sleep(1)`,
		`last_seen:>24h'--`, `last_checked:<24h/*comment*/`,
	}
	for _, input := range cases {
		if _, _, err := Build(input, 2); err == nil {
			t.Errorf("expected error for %q", input)
		}
	}
}

// TestBuildRangeFilterErrorsNameTheExpectedOperator keeps the operator
// requirement actionable for the API error body.
func TestBuildRangeFilterErrorsNameTheExpectedOperator(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"latency:200", "latency expects a comparison operator (>, >=, <, <=, =)"},
		{"score:80", "score expects a comparison operator (>, >=, <, <=, =)"},
		{"last_seen:7d", "last_seen expects a comparison operator (>, >=, <, <=, =)"},
	} {
		_, _, err := Build(tc.input, 2)
		if err == nil {
			t.Fatalf("expected error for %q", tc.input)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%q error = %q, want substring %q", tc.input, err, tc.want)
		}
	}
}

// TestBuildRangeFilterIsParameterized proves user input never appears in the
// SQL text for a valid range term, so quotes and operators cannot escape.
func TestBuildRangeFilterIsParameterized(t *testing.T) {
	for _, input := range []string{
		"latency:>200", "throughput:<=1000", "score:>=80", "unlock_count:=3",
		"last_seen:>7d", "last_checked:<2026-01-01",
	} {
		sql, args, err := Build(input, 2)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if len(args) != 1 {
			t.Fatalf("%s args = %#v", input, args)
		}
		if strings.Contains(sql, strings.SplitN(input, ":", 2)[1]) {
			t.Fatalf("%s leaks the value into SQL: %q", input, sql)
		}
		if !strings.Contains(sql, "$2") {
			t.Fatalf("%s SQL is not parameterized: %q", input, sql)
		}
	}
}
