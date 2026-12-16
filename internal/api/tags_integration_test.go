package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestTagCatalogAndSuggestionsIntegration(t *testing.T) {
	f := newNodesAPIFixture(t)
	defer f.cleanup()

	f.insertNode(t, testNodeInput{
		Server: "jp1.example.com", DisplayName: "JP 01", MetricCountry: "JP",
		TagKeys: []string{"iptype:residential"},
	})
	f.insertNode(t, testNodeInput{
		Server: "jp2.example.com", DisplayName: "JP 02", MetricCountry: "JP",
		TagKeys: []string{"iptype:datacenter"},
	})
	us := f.insertNode(t, testNodeInput{
		Server: "us1.example.com", DisplayName: "US 01", MetricCountry: "US",
	})

	// Tag a node without seeded tag_keys: recalculating tag_keys from node_tags
	// would otherwise drop the manually seeded iptype rows on JP nodes.
	if rec := f.do(t, http.MethodPost, "/api/v1/nodes/"+us+"/tags", f.tenantID,
		`{"add":["use:test"],"remove":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("tag node status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec := f.do(t, http.MethodGet, "/api/v1/tags", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list tags status = %d body=%s", rec.Code, rec.Body.String())
	}
	var catalog tagUsageListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	counts := map[string]int{}
	for _, tag := range catalog.Tags {
		counts[tag.Namespace+":"+tag.Value] = tag.NodeCount
	}
	if counts["use:test"] != 1 {
		t.Fatalf("use:test count = %d, want 1; catalog=%+v", counts["use:test"], catalog.Tags)
	}

	rec = f.do(t, http.MethodGet, "/api/v1/tag-rules/suggestions", f.tenantID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("suggestions status = %d body=%s", rec.Code, rec.Body.String())
	}
	var suggestions tagRuleSuggestionListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &suggestions); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}
	byTag := map[string]tagRuleSuggestionResponse{}
	for _, item := range suggestions.Suggestions {
		if len(item.Add) > 0 {
			byTag[item.Add[0]] = item
		}
	}
	if got := byTag["region:jp"]; got.MatchedNodes != 2 || got.Condition != "country:JP" {
		t.Fatalf("region:jp suggestion = %+v", got)
	}
	if got := byTag["region:us"]; got.MatchedNodes != 1 {
		t.Fatalf("region:us suggestion = %+v", got)
	}
	if got := byTag["line:residential"]; got.MatchedNodes != 1 || got.Condition != "iptype:residential" {
		t.Fatalf("line:residential suggestion = %+v", got)
	}
	if got := byTag["line:datacenter"]; got.MatchedNodes != 1 {
		t.Fatalf("line:datacenter suggestion = %+v", got)
	}
	for tag := range byTag {
		if len(tag) >= 4 && tag[:4] == "cap:" {
			t.Fatalf("name-keyword suggestions must not be produced, got %s", tag)
		}
	}
}
