package ingest

import (
	"testing"

	"haomesh/internal/model"
)

func TestNameProcessor(t *testing.T) {
	processor, err := newNameProcessor(&model.Source{
		NameReplacements: []model.NameReplacement{
			{Pattern: `(?i)netflix`, Replacement: "NF"},
			{Pattern: `\s+`, Replacement: " "},
		},
		UniqueNames: true,
	})
	if err != nil {
		t.Fatalf("processor: %v", err)
	}
	first := processor.apply("Netflix  JP 01")
	second := processor.apply("Netflix  JP 01")
	third := processor.apply("Plain node")
	if first != "NF JP 01" || second != "NF JP 01 #2" || third != "Plain node" {
		t.Fatalf("names = %q, %q, %q", first, second, third)
	}

	if _, err := newNameProcessor(&model.Source{NameReplacements: []model.NameReplacement{{Pattern: "["}}}); err == nil {
		t.Fatal("invalid replacement pattern must be rejected")
	}
}
