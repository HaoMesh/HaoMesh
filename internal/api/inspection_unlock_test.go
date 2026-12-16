package api

import (
	"testing"

	"haomesh/internal/engine/inspection"
)

func TestFilterAIProviders(t *testing.T) {
	exec := &inspectionExecutor{}
	candidates := []inspection.AIProviderTarget{
		{Name: "OpenAI", TagSlug: "openai", URL: "https://chatgpt.com/"},
		{Name: "Anthropic", TagSlug: "claude", URL: "https://claude.ai/"},
		{Name: "xAI Grok", TagSlug: "grok", URL: "https://x.ai/"},
	}

	got, err := exec.filterAIProviders(candidates, []string{"grok", "OPENAI", "openai"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 unique matched targets, got %d", len(got))
	}
	if got[0].Name != "xAI Grok" || got[1].Name != "OpenAI" {
		t.Fatalf("unexpected order/targets: %+v", got)
	}

	if _, err := exec.filterAIProviders(candidates, []string{"nonexistent-site"}); err == nil {
		t.Fatalf("expected error for unknown target")
	}
}
