package ingest

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"haomesh/internal/tenancy"
)

func TestRedactRawEntryKeepsNonSecretFields(t *testing.T) {
	raw := `{"name":"jp-1","type":"vless","server":"jp.example.com","port":443,"uuid":"11111111-1111-1111-1111-111111111111","username":"u","password":"p","network":"ws","ws-opts":{"path":"/ws","headers":{"Authorization":"Bearer secret"}}}`
	out := redactRawEntry(raw)
	for _, leaked := range []string{"11111111-1111-1111-1111-111111111111", `"u"`, `"p"`, "Bearer secret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("redacted raw entry leaked %q: %s", leaked, out)
		}
	}
	for _, kept := range []string{`"name":"jp-1"`, `"type":"vless"`, `"server":"jp.example.com"`, `"port":443`, `"network":"ws"`, `"/ws"`} {
		if !strings.Contains(out, kept) {
			t.Fatalf("redacted raw entry lost %q: %s", kept, out)
		}
	}
}

func TestRedactRawEntryReplacesMalformedJSON(t *testing.T) {
	if got := redactRawEntry("{not json"); got != "[redacted raw entry]" {
		t.Fatalf("malformed raw entry = %q", got)
	}
	if got := redactRawEntry(""); got != "" {
		t.Fatalf("empty raw entry = %q", got)
	}
}

func TestSealedSnapshotContentDoesNotContainPlaintext(t *testing.T) {
	svc := NewServiceWithSecretKey(nil, []byte("identity-key"), []byte("node-secret-key"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if svc == nil || svc.secrets == nil {
		t.Fatal("service secret box not initialized")
	}
	scope := tenancy.Scope{TenantID: uuid.NewString()}
	plain := "vless://11111111-1111-1111-1111-111111111111@node.example.com:443?security=tls#jp-1\n"
	ref, err := svc.sealSnapshotContent(scope, uuid.NewString(), plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref, "sealed:v1:") {
		t.Fatalf("snapshot ref = %q", ref)
	}
	if strings.Contains(ref, "11111111-1111") || strings.Contains(ref, "node.example.com") {
		t.Fatalf("sealed snapshot leaked plaintext: %s", ref)
	}
}
