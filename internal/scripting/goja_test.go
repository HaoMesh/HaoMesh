package scripting

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunPostScriptTransformFunction(t *testing.T) {
	got, err := RunPostScript(context.Background(),
		`function transform(content) { return content.replace("old", "new") }`, "old value")
	if err != nil || got != "new value" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestRunPostScriptReturnAndAssignment(t *testing.T) {
	got, err := RunPostScript(context.Background(), `content.toUpperCase()`, "abc")
	if err != nil || got != "ABC" {
		t.Fatalf("return form: %q %v", got, err)
	}
	got, err = RunPostScript(context.Background(), `content = content + "!"`, "abc")
	if err != nil || got != "abc!" {
		t.Fatalf("assign form: %q %v", got, err)
	}
}

func TestRunPostScriptTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := RunPostScript(ctx, `while (true) {}`, "x")
	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestRunPostScriptEmpty(t *testing.T) {
	got, err := RunPostScript(context.Background(), "  ", "keep")
	if err != nil || got != "keep" {
		t.Fatalf("empty script changed content: %q %v", got, err)
	}
}
