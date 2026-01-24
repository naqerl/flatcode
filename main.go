package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"opencode-flat/client"
	"opencode-flat/config"
	"opencode-flat/events"
	"opencode-flat/internal"
	"opencode-flat/session"
	"opencode-flat/terminal"

	"golang.org/x/term"
)

func main() {
	// Load configuration from environment
	cfg := config.LoadFromEnv()

	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set up signal handling
	sigChan := make(chan os.Signal, 1)
	shutdownChan := make(chan struct{}, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Create a new client connecting to opencode server
	c, err := client.NewClientWithResponses(cfg.GetServerAddress())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create client: %v\n", err)
		os.Exit(1)
	}

	// Get current working directory
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get current working directory: %v\n", err)
		os.Exit(1)
	}

	// Create shared state
	state := session.NewSharedState()

	// Create event channel for TUI
	eventChan := make(chan map[string]any, cfg.EventBufferSize)

	var wg sync.WaitGroup

	// Start session fetching
	wg.Add(1)
	go func() {
		defer wg.Done()
		session.ListAndSelectSession(ctx, c, cwd, state, eventChan)
	}()

	// Start event subscription
	wg.Add(1)
	go func() {
		defer wg.Done()
		events.Subscribe(ctx, c, state, eventChan)
	}()

	fmt.Println(internal.AppTitle)
	fmt.Println(internal.ConnectMsg)

	// Set terminal to raw mode for immediate character reading
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set terminal to raw mode: %v\n", err)
		os.Exit(1)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	inputChan := make(chan terminal.InputAction)

	// Start input reader
	go terminal.StartInputReader(ctx, inputChan, shutdownChan)

	// Start display coordinator
	display := terminal.NewDisplayCoordinator(cfg.VerboseEvents, c, cwd)
	go display.Start(ctx, eventChan, inputChan, state, eventChan)

	// wait for shutdown signal
	select {
	case <-sigChan:
		// Restore terminal before printing
		term.Restore(int(os.Stdin.Fd()), oldState)
		fmt.Println(internal.ShutdownMsg)
	case <-shutdownChan:
		// Restore terminal before printing
		term.Restore(int(os.Stdin.Fd()), oldState)
		fmt.Println(internal.CtrlCMsg)
	case <-ctx.Done():
		// Restore terminal before printing
		term.Restore(int(os.Stdin.Fd()), oldState)
		fmt.Println(internal.ContextMsg)
	}
	cancel()

	// Wait for goroutines to finish
	wg.Wait()
}
