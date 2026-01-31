package main

import (
	"fmt"
	"log/slog"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/app"
	"github.com/ai-shift/flatcode/internal/config"
	"github.com/ai-shift/flatcode/internal/provider/opencode"
	"github.com/ai-shift/flatcode/internal/ui"
)

func main() {
	// Setup logging to file
	logFilePath := os.Getenv("FLATCODE_LOG_PATH")
	if logFilePath == "" {
		logFilePath = "/tmp/flatcode.log"
	}

	f, err := os.OpenFile(logFilePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0664)
	if err != nil {
		slog.Error("failed to open log file", "err", err)
		os.Exit(1)
	}
	defer f.Close()

	handler := slog.NewTextHandler(f, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})
	logger := slog.New(handler)
	slog.SetDefault(logger)
	slog.Debug("test debug message")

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
