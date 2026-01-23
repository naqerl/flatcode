package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"opencode-flat/client"
)

func moveToLineStart() {
	fmt.Print("\r")
}

func clearLine() {
	fmt.Print("\033[K")
}

func moveUpOneLine() {
	fmt.Print("\033[A")
}

func clearPromptLine() {
	moveToLineStart()
	clearLine()
}

func moveUpLines(n int) {
	for i := 0; i < n; i++ {
		fmt.Print("\033[A")
	}
}

func restorePromptLine(input string) {
	fmt.Printf("Enter text: %s", input)
}

func main() {
	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set up signal handling
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Create a new client connecting to opencode on 127.0.0.1:4096
	c, err := client.NewClientWithResponses("http://127.0.0.1:4096")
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
	state := NewSharedState()

	// Create event channel for TUI
	events := make(chan map[string]any, 100)

	var wg sync.WaitGroup

	// Start session fetching
	wg.Go(func() {
		listSessions(ctx, c, cwd, state)
	})

	// Start event subscription
	wg.Go(func() {
		subscribeToEvents(ctx, c, state, events)
	})

	fmt.Println("OpenCode CLI Client")
	fmt.Println("Connecting to OpenCode server...")

	// Send server events to Bubbletea
	go func() {
		for {
			events <- map[string]any{
				"test": time.Now(),
			}
			time.Sleep(3 * time.Second)
		}
	}()

	promptLoop := make(chan string)
	go func() {
		reader := bufio.NewReader(os.Stdin)
		fmt.Print("Enter text: ")
		for {
			r, _, err := reader.ReadRune()
			if err != nil {
				break
			}
			if r == '\n' {
				fmt.Print("\n")
				text := state.GetInput()
				promptLoop <- text
				state.SetInput("")
				fmt.Print("Enter text: ")
			} else {
				currentInput := state.GetInput() + string(r)
				state.SetInput(currentInput)
				fmt.Print(string(r))
			}
		}
	}()

	// Run in a goroutine so we can handle signals
	go func() {
		for {
			select {
			case evt := <-events:
				currentInput := state.GetInput()
				eventLine := fmt.Sprintf("Got event %v", evt)
				state.AddEventLine(eventLine)
				clearPromptLine()
				fmt.Println(eventLine)
				restorePromptLine(currentInput)
			case prompt := <-promptLoop:
				fmt.Println("Got prompt", prompt)
			}
		}
	}()

	// wait for shutdown signal
	<-sigChan
	fmt.Println("\nReceived shutdown signal, exiting...")
	cancel()

	// Wait for goroutines to finish
	wg.Wait()
}

func listSessions(ctx context.Context, c *client.ClientWithResponses, directory string, state *SharedState) {
	resp, err := c.SessionListWithResponse(ctx, &client.SessionListParams{
		Directory: &directory,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to list sessions: %v\n", err)
		return
	}

	if resp.JSON200 == nil || len(*resp.JSON200) == 0 {
		fmt.Println("No sessions found for this directory")
		return
	}

	sessions := *resp.JSON200
	fmt.Printf("Found %d session(s)\n", len(sessions))

	// Sort by Time.Updated descending (most recent first)
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Time.Updated > sessions[j].Time.Updated
	})

	// Select the most recently updated session
	activeSession := sessions[0]
	state.SetActiveSession(&activeSession)
}

func subscribeToEvents(ctx context.Context, c *client.ClientWithResponses, state *SharedState, events chan<- map[string]any) {
	// Wait for session to be ready
	if err := state.WaitForReady(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to wait for session: %v\n", err)
		return
	}

	resp, err := c.EventSubscribe(ctx, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to subscribe to events: %v\n", err)
		return
	}
	defer resp.Body.Close()

	// Read events from the response stream
	scanner := bufio.NewScanner(resp.Body)
	for {
		select {
		case <-ctx.Done():
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					fmt.Fprintf(os.Stderr, "Error reading events: %v\n", err)
				}
				return
			}
			line := scanner.Text()
			if event := parseEvent(line); event != nil {
				// Filter events by active session
				select {
				case events <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

func parseEvent(line string) map[string]any {
	// SSE format: data: <json>
	if !strings.HasPrefix(line, "data: ") {
		return nil
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		return nil
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(jsonData), &event); err != nil {
		return nil
	}

	return event
}

func shouldProcessEvent(event map[string]any, state *SharedState) bool {
	eventType, ok := event["type"].(string)
	if !ok {
		return false
	}

	properties, ok := event["properties"].(map[string]any)
	if !ok {
		// Events without properties are session-less, process them
		return true
	}

	// Check for sessionID in properties
	if sessionID, ok := properties["sessionID"].(string); ok {
		return state.IsActiveSession(sessionID)
	}

	// Check for session info (for session.created, session.updated, session.deleted)
	if info, ok := properties["info"].(map[string]any); ok {
		if sessionID, ok := info["id"].(string); ok {
			return state.IsActiveSession(sessionID)
		}
	}

	// Session-less events (TUI events, VCS events, etc.)
	sessionlessEvents := map[string]bool{
		"tui.command.execute": true,
		"tui.prompt.append":   true,
		"tui.toast.show":      true,
		"tui.session.select":  true,
		"vcs.branch.updated":  true,
		"project.updated":     true,
	}

	if sessionlessEvents[eventType] {
		return true
	}

	// For unknown events without sessionID, don't filter
	return false
}
