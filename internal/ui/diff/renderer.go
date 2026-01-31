package diff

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

// New is the public constructor function variable that will be assigned
// to the private implementation constructor in delta.go
var New func() Renderer
