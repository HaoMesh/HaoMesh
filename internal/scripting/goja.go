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

// RunPostScript evaluates script against content and returns the transformed
// document. Supported contracts:
//   - define `function transform(content) { ... return text }`
//   - or return a string as the script's last expression
//   - or assign a new string to the global `content`
func RunPostScript(ctx context.Context, script, content string) (string, error) {
	if strings.TrimSpace(script) == "" {
		return content, nil
	}
	vm := goja.New()
	if err := vm.Set("content", content); err != nil {
		return "", err
	}
	timeout := DefaultTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < timeout {
			timeout = remaining
		} else if remaining <= 0 {
			return "", context.DeadlineExceeded
		}
	}
	timer := time.AfterFunc(timeout, func() { vm.Interrupt("script timeout") })
	defer timer.Stop()

	value, err := vm.RunString(script)
	if err != nil {
		return "", fmt.Errorf("script: %w", err)
	}
	if fn, ok := goja.AssertFunction(vm.Get("transform")); ok {
		result, err := fn(goja.Undefined(), vm.ToValue(content))
		if err != nil {
			return "", fmt.Errorf("script transform: %w", err)
		}
		if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
			return "", fmt.Errorf("script transform returned no value")
		}
		return result.String(), nil
	}
	if value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
		if s, ok := value.Export().(string); ok {
			return s, nil
		}
	}
	if next := vm.Get("content"); next != nil {
		if s, ok := next.Export().(string); ok {
			return s, nil
		}
	}
	return content, nil
}
