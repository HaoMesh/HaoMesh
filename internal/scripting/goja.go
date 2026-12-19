// Package scripting hosts the optional Goja-based share post-processing
// scripts. A script receives the rendered document as a string and returns a
// replacement string. No host APIs (filesystem, network, require) are exposed.
package scripting

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const DefaultTimeout = 2 * time.Second

// Result is the outcome of a post-processing run. Nodes is non-nil only when
// the script reported the surviving node names, so callers can keep their
// node count and snapshot diff in sync with the rewritten document.
type Result struct {
	Content string
	Nodes   []string
}

// Run evaluates script against content and returns the transformed document.
// Supported contracts:
//   - define `function transform(content) { ... return text }`
//   - return a string as the script's last expression
//   - assign a new string to the global `content`
//
// Optional node reporting: the script may set `nodes` to an array of strings,
// or return `{ content, nodes }`, so post-filtering keeps counts accurate.
func Run(ctx context.Context, script, content string) (Result, error) {
	if strings.TrimSpace(script) == "" {
		return Result{Content: content}, nil
	}
	vm := goja.New()
	if err := vm.Set("content", content); err != nil {
		return Result{}, err
	}
	timeout := DefaultTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < timeout {
			timeout = remaining
		} else if remaining <= 0 {
			return Result{}, context.DeadlineExceeded
		}
	}
	timer := time.AfterFunc(timeout, func() { vm.Interrupt("script timeout") })
	defer timer.Stop()

	value, err := vm.RunString(script)
	if err != nil {
		return Result{}, fmt.Errorf("script: %w", err)
	}
	if fn, ok := goja.AssertFunction(vm.Get("transform")); ok {
		result, err := fn(goja.Undefined(), vm.ToValue(content))
		if err != nil {
			return Result{}, fmt.Errorf("script transform: %w", err)
		}
		return decodeResult(vm, result)
	}
	if value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
		return decodeResult(vm, value)
	}
	if next := vm.Get("content"); next != nil {
		if s, ok := next.Export().(string); ok {
			return Result{Content: s, Nodes: exportedNodes(vm.Get("nodes"))}, nil
		}
	}
	return Result{Content: content, Nodes: exportedNodes(vm.Get("nodes"))}, nil
}

func decodeResult(vm *goja.Runtime, value goja.Value) (Result, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return Result{}, fmt.Errorf("script returned no value")
	}
	if s, ok := value.Export().(string); ok {
		return Result{Content: s, Nodes: exportedNodes(vm.Get("nodes"))}, nil
	}
	if object, ok := value.(*goja.Object); ok {
		if contentValue := object.Get("content"); contentValue != nil {
			text, ok := contentValue.Export().(string)
			if !ok {
				return Result{}, fmt.Errorf("script returned a non-string content")
			}
			return Result{Content: text, Nodes: exportedNodes(object.Get("nodes"))}, nil
		}
	}
	return Result{}, fmt.Errorf("script must return a string or {content, nodes}")
}

func exportedNodes(value goja.Value) []string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	exported, ok := value.Export().([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(exported))
	for _, item := range exported {
		text, ok := item.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// RunPostScript is the string-only convenience wrapper.
func RunPostScript(ctx context.Context, script, content string) (string, error) {
	result, err := Run(ctx, script, content)
	if err != nil {
		return "", err
	}
	return result.Content, nil
}
