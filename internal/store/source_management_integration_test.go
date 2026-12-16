package store

import (
	"context"
	"testing"

	"haomesh/internal/model"
)

func TestSourceManagementRoundTripIntegration(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	scope, cleanup := newDetectionTestTenant(t, s, "Source Management")
	defer cleanup()

	repo := NewSourceRepository(s)
	created, err := repo.Create(ctx, scope, Source{
		Name: "managed", Kind: "subscription_url", URL: "https://example.com/sub",
		Visibility: "private", TrustClass: "T1", Enabled: true,
		RefreshIntervalSec: 1800, ScheduleEnabled: true,
		Headers: map[string]string{"X-Token": "abc"}, Note: "note",
		NameFilter: "(?i)netflix", ProtocolAllow: []string{"vmess"}, ProtocolDeny: []string{"ss"},
		Logo: "data:image/png;base64,AAAA", GroupName: "main", ParseUsage: true,
		InsecureTLS: true, RecheckAfterRefresh: true, AutoCountry: true,
		NameReplacements: []model.NameReplacement{{Pattern: `(?i)netflix`, Replacement: "NF"}},
		UniqueNames:      true,
		ProxyNodeID:      "00000000-0000-0000-0000-0000000000cc",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ScheduleEnabled != true || created.Headers["X-Token"] != "abc" ||
		created.Note != "note" || created.NameFilter != "(?i)netflix" ||
		len(created.ProtocolAllow) != 1 || len(created.ProtocolDeny) != 1 {
		t.Fatalf("created = %+v", created)
	}
	if created.Logo == "" || created.GroupName != "main" || !created.ParseUsage ||
		!created.InsecureTLS || !created.RecheckAfterRefresh || !created.AutoCountry ||
		len(created.NameReplacements) != 1 || !created.UniqueNames ||
		created.ProxyNodeID != "00000000-0000-0000-0000-0000000000cc" {
		t.Fatalf("created management fields = %+v", created)
	}

	loaded, err := repo.Get(ctx, scope, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if loaded.Headers["X-Token"] != "abc" || loaded.Note != "note" || loaded.ProtocolAllow[0] != "vmess" ||
		loaded.GroupName != "main" || loaded.NameReplacements[0].Replacement != "NF" {
		t.Fatalf("loaded = %+v", loaded)
	}

	disabled := false
	note := "changed"
	headers := map[string]string{"X-New": "1"}
	filter := ""
	allow := []string{"trojan"}
	deny := []string{}
	updated, err := repo.Update(ctx, scope, created.ID, SourceUpdate{
		ScheduleEnabled: &disabled, Note: &note, Headers: &headers,
		NameFilter: &filter, ProtocolAllow: &allow, ProtocolDeny: &deny,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.ScheduleEnabled || updated.Note != "changed" || updated.Headers["X-New"] != "1" ||
		updated.NameFilter != "" || len(updated.ProtocolAllow) != 1 || updated.ProtocolAllow[0] != "trojan" ||
		len(updated.ProtocolDeny) != 0 {
		t.Fatalf("updated = %+v", updated)
	}
}
