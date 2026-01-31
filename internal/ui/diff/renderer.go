package diff

import (
	"fmt"
	"os/exec"
)

// Renderer is the abstract interface for rendering diffs
type Renderer interface {
	// RenderDiff renders a diff between before/after content
	// Returns the rendered output or an error
	RenderDiff(before, after, filename string) (string, error)

	// RenderPatch renders a unified diff patch
	// Returns the rendered output or an error
	RenderPatch(patch string) (string, error)

	// Name returns the renderer name
	Name() string
}

// New creates a new diff renderer of the specified type.
// Supported types: "delta" (requires delta binary), "native" (pure Go)
// If rendererType is empty, auto-detects based on delta availability.
func New(rendererType string) (Renderer, error) {
	// Auto-detect if not specified
	if rendererType == "" {
		if hasDelta() {
			rendererType = "delta"
		} else {
			rendererType = "native"
		}
	}

	switch rendererType {
	case "delta":
		return newDeltaRenderer(), nil
	case "native":
		return newNativeRenderer(), nil
	default:
		return nil, fmt.Errorf("unknown diff renderer type: %s (supported: delta, native)", rendererType)
	}
}

// hasDelta checks if the delta binary is available in PATH
func hasDelta() bool {
	_, err := exec.LookPath("delta")
	return err == nil
}
