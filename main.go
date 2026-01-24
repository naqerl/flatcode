// OpenCode Flat CLI - A terminal client for the OpenCode AI coding assistant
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
	sigChan, shutdownChan := setupSignalHandling()

	// Create client and get working directory
	c := createClient(cfg)
	cwd := getCurrentDir()

	// Initialize state and channels
	state := session.NewSharedState()
	eventChan := make(chan map[string]any, cfg.EventBufferSize)

	// Start background goroutines
	var wg sync.WaitGroup
	startSessionFetcher(&wg, ctx, c, cwd, state, eventChan)
	startEventSubscriber(&wg, ctx, c, state, eventChan)

	// Display startup messages
	fmt.Println(internal.AppTitle)
	fmt.Println(internal.ConnectMsg)

	// Setup terminal for raw input
	cleanupTerminal := setupTerminal()
	defer cleanupTerminal()

	// Start terminal I/O
	inputChan := make(chan terminal.InputAction)
	go terminal.StartInputReader(ctx, inputChan, shutdownChan)

	display := terminal.NewDisplayCoordinator(cfg.VerboseEvents, c, cwd)
	go display.Start(ctx, eventChan, inputChan, state, eventChan)

	// Wait for shutdown signal
	waitForShutdown(ctx, sigChan, shutdownChan, cleanupTerminal)
	cancel()
	wg.Wait()
}

// setupSignalHandling configures OS signal handlers
func setupSignalHandling() (chan os.Signal, chan struct{}) {
	sigChan := make(chan os.Signal, 1)
	shutdownChan := make(chan struct{}, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	return sigChan, shutdownChan
}

// createClient creates an OpenCode API client
func createClient(cfg *config.Config) *client.ClientWithResponses {
	c, err := client.NewClientWithResponses(cfg.GetServerAddress())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create client: %v\n", err)
		os.Exit(1)
	}
	return c
}

// getCurrentDir returns the current working directory
func getCurrentDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to get current working directory: %v\n", err)
		os.Exit(1)
	}
	return cwd
}

// startSessionFetcher starts the session fetching goroutine
func startSessionFetcher(wg *sync.WaitGroup, ctx context.Context, c *client.ClientWithResponses, cwd string, state *session.SharedState, eventChan chan<- map[string]any) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		session.ListAndSelectSession(ctx, c, cwd, state, eventChan)
	}()
}

// startEventSubscriber starts the event subscription goroutine
func startEventSubscriber(wg *sync.WaitGroup, ctx context.Context, c *client.ClientWithResponses, state *session.SharedState, eventChan chan<- map[string]any) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		events.Subscribe(ctx, c, state, eventChan)
	}()
}

// setupTerminal sets terminal to raw mode and returns cleanup function
func setupTerminal() func() {
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set terminal to raw mode: %v\n", err)
		os.Exit(1)
	}
	return func() {
		term.Restore(int(os.Stdin.Fd()), oldState)
	}
}

// waitForShutdown waits for shutdown signal and performs cleanup
func waitForShutdown(ctx context.Context, sigChan <-chan os.Signal, shutdownChan <-chan struct{}, cleanup func()) {
	select {
	case <-sigChan:
		cleanup()
		fmt.Println(internal.ShutdownMsg)
	case <-shutdownChan:
		cleanup()
		fmt.Println(internal.CtrlCMsg)
	case <-ctx.Done():
		cleanup()
		fmt.Println(internal.ContextMsg)
	}
}
