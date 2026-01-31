package markdown

import (
	"github.com/charmbracelet/glamour"
)

// Renderer wraps glamour.TermRenderer for markdown rendering
type Renderer struct {
	glamour *glamour.TermRenderer
}

// NewRenderer creates a new markdown renderer with auto style detection
func NewRenderer() (*Renderer, error) {
	// Use glamour's auto style which adapts to terminal background
	r, err := glamour.NewTermRenderer(
		glamour.WithAutoStyle(),
		glamour.WithWordWrap(0), // Let terminal handle wrapping
	)
	if err != nil {
		return nil, err
	}
	return &Renderer{glamour: r}, nil
}

// Render converts markdown text to styled terminal output
func (r *Renderer) Render(markdown string) (string, error) {
	return r.glamour.Render(markdown)
}
