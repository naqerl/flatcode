package main

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"opencode-flat/client"
)

func main() {
	// Set up structured logging
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set up signal handling
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Create a new client connecting to opencode on 127.0.0.1:4096
	c, err := client.NewClientWithResponses("http://127.0.0.1:4096")
	if err != nil {
		slog.Error("Failed to create client", "error", err)
		os.Exit(1)
	}

	// Get current working directory
	cwd, err := os.Getwd()
	if err != nil {
		slog.Error("Failed to get current working directory", "error", err)
		os.Exit(1)
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		listSessions(ctx, c, cwd)
	})

	wg.Go(func() {
		subscribeToEvents(ctx, c)
	})

	// Wait for shutdown signal
	<-sigChan
	slog.Info("Received shutdown signal, cancelling context...")
	cancel()

	// Wait for goroutines to finish
	wg.Wait()
	slog.Info("Shutdown complete")
}

func listSessions(ctx context.Context, c *client.ClientWithResponses, directory string) {
	slog.Info("Listing existing sessions", "directory", directory)

	resp, err := c.SessionListWithResponse(ctx, &client.SessionListParams{
		Directory: &directory,
	})
	if err != nil {
		slog.Error("Failed to list sessions", "error", err)
		return
	}

	if resp.JSON200 == nil {
		slog.Warn("No sessions returned")
		return
	}

	slog.Info("Found sessions", "count", len(*resp.JSON200))
	for i, session := range *resp.JSON200 {
		slog.Info("Session", "index", i, "id", session.Id, "title", session.Title)
	}
}

func subscribeToEvents(ctx context.Context, c *client.ClientWithResponses) {
	slog.Info("Subscribing to events")

	resp, err := c.EventSubscribe(ctx, nil)
	if err != nil {
		slog.Error("Failed to subscribe to events", "error", err)
		return
	}
	defer resp.Body.Close()

	slog.Info("Connected to event stream")

	// Read events from the response stream
	scanner := bufio.NewScanner(resp.Body)
	for {
		select {
		case <-ctx.Done():
			slog.Info("Event subscription cancelled")
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					slog.Error("Error reading events", "error", err)
				}
				return
			}
			line := scanner.Text()
			parseAndPrintEvent(line)
		}
	}
}

func parseAndPrintEvent(line string) {
	// SSE format: data: <json>
	if !strings.HasPrefix(line, "data: ") {
		return
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		return
	}

	var globalEvent map[string]any
	if err := json.Unmarshal([]byte(jsonData), &globalEvent); err != nil {
		slog.Error("Failed to parse event", "error", err, "raw", jsonData)
		return
	}

	// Log the parsed event
	slog.Info("Received event", "value", globalEvent)
}
