package diff

import (
	"fmt"
	"log/slog"
	"time"

	"znkr.io/diff/textdiff"
)

// nativeRenderer implements the Renderer interface using znkr.io/diff
type nativeRenderer struct{}

// newNativeRenderer creates a new native diff renderer
func newNativeRenderer() Renderer {
	return &nativeRenderer{}
}

// init function assigns the private constructor to the public New variable
func init() {
	New = newNativeRenderer
}

// Name returns the renderer name
func (r *nativeRenderer) Name() string {
	return "native"
}

// RenderDiff renders a diff between before/after content using native Go library
func (r *nativeRenderer) RenderDiff(before, after, filename string) (string, error) {
	start := time.Now()
	defer func() {
		duration := time.Since(start)
		if duration > 10*time.Millisecond {
			slog.Info("[PERF] Slow native diff render", "duration", duration, "filename", filename, "beforeLen", len(before), "afterLen", len(after))
		}
	}()

	// Use unified diff format (same as delta output)
	// textdiff.Unified returns the diff in unified format
	result := textdiff.Unified(before, after)

	// Add file headers if not present
	if len(result) > 0 {
		return fmt.Sprintf("--- %s\n+++ %s\n%s", filename, filename, result), nil
	}

	return result, nil
}

// RenderPatch renders a unified diff patch
func (r *nativeRenderer) RenderPatch(patch string) (string, error) {
	// For now, just return the patch as-is since it's already in unified format
	return patch, nil
}
