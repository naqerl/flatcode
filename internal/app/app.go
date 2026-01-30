package app

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/provider"
)

// Application orchestrates the TUI application lifecycle
type Application struct {
	provider provider.AgentProvider
	program  *tea.Program
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// New creates a new Application instance
func New(prov provider.AgentProvider, program *tea.Program) *Application {
	ctx, cancel := context.WithCancel(context.Background())
	return &Application{
		provider: prov,
		program:  program,
		ctx:      ctx,
		cancel:   cancel,
	}
}

// Run starts the application and handles graceful shutdown
func (a *Application) Run() error {
	// Setup signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Start event forwarding goroutine
	a.wg.Add(1)
	go a.forwardEvents()

	// Handle shutdown signals in background
	go a.handleSignals(sigChan)

	// Run the TUI program
	_, err := a.program.Run()

	// Cleanup
	a.Shutdown()

	return err
}

// forwardEvents forwards provider events to the TUI program
func (a *Application) forwardEvents() {
	defer a.wg.Done()

	for {
		select {
		case <-a.ctx.Done():
			return
		case evt := <-a.provider.Events():
			if a.ctx.Err() != nil {
				return
			}
			a.program.Send(evt)
		}
	}
}

// handleSignals handles OS signals for graceful shutdown
func (a *Application) handleSignals(sigChan chan os.Signal) {
	select {
	case <-sigChan:
		a.Shutdown()
		os.Exit(0)
	case <-a.ctx.Done():
		return
	}
}

// Shutdown gracefully shuts down the application
func (a *Application) Shutdown() {
	a.cancel()
	a.provider.Close()
	a.wg.Wait()
}

// SendMessage sends a message to the provider and handles errors
func (a *Application) SendMessage(content string) error {
	if content == "" {
		return nil
	}

	// Send in background to not block the UI
	go func() {
		if err := a.provider.SendMessage(a.ctx, content); err != nil {
			// Send error back to UI
			a.program.Send(provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error sending message: %v", err)},
			})
		}
	}()

	return nil
}

// Context returns the application context
func (a *Application) Context() context.Context {
	return a.ctx
}

// Cancel cancels the application context
func (a *Application) Cancel() {
	a.cancel()
}
