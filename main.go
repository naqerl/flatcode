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
	cfg := config.MustLoad()
	prov := opencode.New(cfg.ServerURL)
	model := ui.NewModel(prov)
	program := tea.NewProgram(model)
	application := app.New(prov, program)
	if err := application.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v\n", err)
		os.Exit(1)
	}
}
