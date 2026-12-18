package share

import (
	"context"
	"strings"
	"testing"

	"haomesh/internal/model"
)

func TestApplyShareScript(t *testing.T) {
	doc := &Document{Content: []byte("hello old"), ETag: computeETag([]byte("hello old"))}
	sh := &model.Share{NodeScript: `function transform(content) { return content.replace("old", "new") }`}
	got, err := (&Service{}).applyShareScript(context.Background(), sh, doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Content) != "hello new" || got.ETag != computeETag(got.Content) {
		t.Fatalf("scripted doc = %q %q", got.Content, got.ETag)
	}
	doc2 := &Document{Content: []byte("hello old"), ETag: computeETag([]byte("hello old"))}
	got, err = (&Service{}).applyShareScript(context.Background(), &model.Share{}, doc2)
	if err != nil || string(got.Content) != "hello old" {
		t.Fatalf("empty script should passthrough: %q %v", got.Content, err)
	}
	_, err = (&Service{}).applyShareScript(context.Background(), &model.Share{NodeScript: "throw new Error('x')"}, doc)
	if err == nil || !strings.Contains(err.Error(), "node script") {
		t.Fatalf("expected script error, got %v", err)
	}
}
