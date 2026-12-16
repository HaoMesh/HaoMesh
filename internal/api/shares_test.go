package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"haomesh/internal/config"
	"haomesh/internal/store"
)

func TestETagMatches(t *testing.T) {
	const etag = `"abc123"`
	cases := []struct {
		header string
		match  bool
	}{
		{"", false},
		{etag, true},
		{`W/` + etag, true},
		{`"other", ` + etag, true},
		{"*", true},
		{`"other"`, false},
	}
	for _, tc := range cases {
		if got := etagMatches(tc.header, etag); got != tc.match {
			t.Fatalf("etagMatches(%q) = %v, want %v", tc.header, got, tc.match)
		}
	}
}

func TestIsPublicSharePath(t *testing.T) {
	cases := map[string]bool{
		"/api/v1/share/abc":   true,
		"/api/v1/share/":      false,
		"/api/v1/share/abc/x": false,
		"/api/v1/shares":      false,
		"/api/v1/shares/abc":  false,
		"/api/v1/share":       false,
		"/healthz":            false,
	}
	for path, want := range cases {
		if got := isPublicSharePath(path); got != want {
			t.Fatalf("isPublicSharePath(%q) = %v, want %v", path, got, want)
		}
	}
}

// The public share route must not require a tenant header, even in production.
func TestPublicShareBypassesTenantMiddleware(t *testing.T) {
	server := NewServer(config.Config{AppEnv: "production", HTTPAddr: ":0"}, nil, testLogger())

	req := httptest.NewRequest(http.MethodGet, "/api/v1/share/not-a-token", nil)
	rec := httptest.NewRecorder()
	server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public share without tenant = %d, want 404 (middleware must bypass), body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/shares", nil)
	rec = httptest.NewRecorder()
	server.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("tenant endpoint without header = %d, want 401", rec.Code)
	}
}

func TestParseShareExpiry(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		set     bool
		clear   bool
		wantErr bool
	}{
		{name: "omitted"},
		{name: "clear", raw: "null", clear: true},
		{name: "valid", raw: `"2030-01-02T03:04:05Z"`, set: true},
		{name: "wrong type", raw: "123", wantErr: true},
		{name: "invalid date", raw: `"not-a-date"`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw json.RawMessage
			if tc.raw != "" {
				raw = json.RawMessage(tc.raw)
			}
			got, clear, err := parseShareExpiry(raw)
			if (err != nil) != tc.wantErr {
				t.Fatalf("parseShareExpiry(%s) error = %v, wantErr %v", tc.raw, err, tc.wantErr)
			}
			if clear != tc.clear || (got != nil) != tc.set {
				t.Fatalf("parseShareExpiry(%s) = (%v, %v), want set=%v clear=%v", tc.raw, got, clear, tc.set, tc.clear)
			}
		})
	}
}

func TestRequestLoggingRedactsShareToken(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	handler := withLogging(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/share/super-secret-token", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	out := buf.String()
	if strings.Contains(out, "super-secret-token") {
		t.Fatalf("request log leaked the token: %s", out)
	}
	if !strings.Contains(out, "/api/v1/share/{token}") {
		t.Fatalf("request log did not use the redacted path: %s", out)
	}
}

func TestAuditSharePaidOverrideLogsWithoutSecret(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	server := &Server{cfg: config.Config{AppEnv: "test"}, logger: logger}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/share/token", nil)
	req.Header.Set("X-Device-Fingerprint", "device")

	server.auditSharePaidOverride(req, &store.Share{
		ID: "share-id", TenantID: "tenant-id", AllowPaid: false, TokenHash: "secret-token-hash",
	}, "public_token")
	if buf.Len() != 0 {
		t.Fatalf("allowPaid=false logged an audit event: %s", buf.String())
	}

	server.auditSharePaidOverride(req, &store.Share{
		ID: "share-id", TenantID: "tenant-id", AllowPaid: true, TokenHash: "secret-token-hash",
	}, "public_token")
	output := buf.String()
	for _, want := range []string{"tenant_id=tenant-id", "share_id=share-id", "actor=public_token"} {
		if !strings.Contains(output, want) {
			t.Fatalf("audit log missing %q: %s", want, output)
		}
	}
	if strings.Contains(output, "secret-token-hash") {
		t.Fatalf("audit log leaked the token hash: %s", output)
	}
}
