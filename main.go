package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/app"
	"github.com/ai-shift/flatcode/internal/config"
	"github.com/ai-shift/flatcode/internal/provider/opencode"
	"github.com/ai-shift/flatcode/internal/ui"
)

func main() {
	// Load configuration
	cfg := config.MustLoad()

	// Create provider
	prov := opencode.NewProvider(cfg.ServerURL)

	// Create TUI model
	model := ui.NewModel(prov)

	// Create TUI program
	program := tea.NewProgram(model)

	// Create and run application
	application := app.New(prov, program)

	if err := application.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v\n", err)
		os.Exit(1)
	}
}
