package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"opencode-flat/client"

	"golang.org/x/term"
)

func moveToLineStart() {
	fmt.Print("\r")
}

func clearLine() {
	fmt.Print("\033[K")
}

func clearPromptLine() {
	moveToLineStart()
	clearLine()
}

func restorePromptLine(input string) {
	fmt.Printf("\r\033[KEnter text: %s", input)
}

func main() {
	// Create context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set up signal handling
	sigChan := make(chan os.Signal, 1)
	shutdownChan := make(chan struct{}, 1)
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

	// Set terminal to raw mode for immediate character reading
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set terminal to raw mode: %v\n", err)
		os.Exit(1)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	// Send server events to Bubbletea
	go func() {
		for {
			events <- map[string]any{
				"properties": time.Now(),
                                "type": "mock",
			}
			time.Sleep(3 * time.Second)
		}
	}()

	type inputAction struct {
		actionType string // "submit", "char", "backspace", "ctrl-c", "ctrl-a", "ctrl-e", "ctrl-w", "ctrl-k", "ctrl-u", "alt-f", "alt-b", "left", "right"
		char       rune
	}

	inputChan := make(chan inputAction)

	// Input reader goroutine - only reads from stdin
	go func() {
		reader := bufio.NewReader(os.Stdin)
		for {
			select {
			case <-ctx.Done():
				slog.Debug("Input reader shutting down")
				return
			default:
				r, _, err := reader.ReadRune()
				if err != nil {
					break
				}
				slog.Debug("Read character from stdin", "char", string(r), "code", int(r))

				// Handle special control sequences
				if r == '\r' || r == '\n' {
					select {
					case inputChan <- inputAction{actionType: "submit"}:
					case <-ctx.Done():
						slog.Debug("Input reader shutting down on context cancel")
						return
					}
				} else if r == 127 || r == 8 { // backspace
					select {
					case inputChan <- inputAction{char: 0}: // special marker for backspace
					case <-ctx.Done():
						slog.Debug("Input reader shutting down on context cancel")
						return
					}
				} else if r == 3 { // Ctrl-C
					close(shutdownChan)
				} else if r == 1 { // Ctrl-A (beginning of line)
					inputChan <- inputAction{actionType: "ctrl-a"}
				} else if r == 5 { // Ctrl-E (end of line)
					inputChan <- inputAction{actionType: "ctrl-e"}
				} else if r == 23 { // Ctrl-W (delete word backward)
					inputChan <- inputAction{actionType: "ctrl-w"}
				} else if r == 11 { // Ctrl-K (kill to end of line)
					inputChan <- inputAction{actionType: "ctrl-k"}
				} else if r == 21 { // Ctrl-U (kill entire line)
					inputChan <- inputAction{actionType: "ctrl-u"}
				} else if r == 27 { // ESC - potential Alt sequence or arrow keys
					// Read next character to check for Alt+key or arrow keys
					r2, _, err := reader.ReadRune()
					if err == nil {
						if r2 == 'f' { // Alt-F (forward word)
							inputChan <- inputAction{actionType: "alt-f"}
						} else if r2 == 'b' { // Alt-B (backward word)
							inputChan <- inputAction{actionType: "alt-b"}
						} else if r2 == '[' { // Arrow keys start with ESC [
							r3, _, err := reader.ReadRune()
							if err == nil {
								if r3 == 'C' { // Right arrow
									inputChan <- inputAction{actionType: "right"}
								} else if r3 == 'D' { // Left arrow
									inputChan <- inputAction{actionType: "left"}
								} else {
									slog.Debug("Unknown arrow sequence", "code", int(r3))
								}
							}
						} else {
							// Unknown escape sequence, ignore for now
							slog.Debug("Unknown escape sequence", "first", int(r), "second", int(r2))
						}
					}
				} else {
					inputChan <- inputAction{actionType: "char", char: r}
				}
			}
		}
	}()

	// Display coordinator goroutine - handles all terminal output
	go func() {
		cursorPos := 0
		fmt.Print("Enter text: ")
		for {
			select {
			case <-ctx.Done():
				slog.Debug("Display coordinator shutting down")
				return
			case evt := <-events:
				currentInput := state.GetInput()
                                
				eventLine := fmt.Sprintf("Got event %s", evt["type"])
				state.AddEventLine(eventLine)
				clearPromptLine()
				fmt.Println(eventLine)
				restorePromptLine(currentInput)
				// Restore cursor to its previous position
				if cursorPos < len(currentInput) {
					// Move cursor back from end to correct position
					for i := len(currentInput); i > cursorPos; i-- {
						fmt.Print("\b")
					}
				}
			case action := <-inputChan:
				currentInput := state.GetInput()
				switch action.actionType {
				case "submit":
					slog.Debug("Submit action")
					fmt.Print("\r\n")
					text := state.GetInput()

					// Send message to OpenCode session
					session := state.GetActiveSession()
					if session != nil {
						fmt.Printf("Sending to session %s: %s\r\n", session.Id, text)

						// Construct prompt body manually as JSON
						bodyData := map[string]interface{}{
							"parts": []map[string]interface{}{
								{"text": text, "type": "text"},
							},
						}
						bodyJSON, err := json.Marshal(bodyData)
						if err != nil {
							fmt.Fprintf(os.Stderr, "Error marshaling prompt body: %v\r\n", err)
						} else {
							resp, err := c.SessionPromptWithBodyWithResponse(ctx, session.Id, nil, "application/json", bytes.NewReader(bodyJSON))
							if err != nil {
								fmt.Fprintf(os.Stderr, "Error sending message: %v\r\n", err)
							} else if resp.HTTPResponse != nil {
								fmt.Printf("Message sent successfully (status: %d)\r\n", resp.HTTPResponse.StatusCode)
							} else {
								fmt.Printf("Message sent with unknown response\r\n")
							}
						}
					} else {
						fmt.Printf("No active session\r\n")
					}

					state.SetInput("")
					cursorPos = 0
					fmt.Print("Enter text: ")
				case "backspace":
					slog.Debug("Backspace action")
					if cursorPos > 0 {
						newInput := currentInput[:cursorPos-1] + currentInput[cursorPos:]
						state.SetInput(newInput)
						cursorPos--
						clearPromptLine()
						fmt.Print("Enter text: " + newInput)
						// Move cursor back to position
						for i := len(newInput); i > cursorPos; i-- {
							fmt.Print("\b")
						}
					}
				case "ctrl-c":
					slog.Debug("Ctrl-C received, exiting")
					fmt.Print("\r\n")
					close(shutdownChan)
				case "left":
					// Move cursor left (but not before position 0)
					if cursorPos > 0 {
						fmt.Print("\b")
						cursorPos--
					}
				case "right":
					// Move cursor right (but not past end of input)
					if cursorPos < len(currentInput) {
						fmt.Print(string(currentInput[cursorPos]))
						cursorPos++
					}
				case "ctrl-a":
					// Move cursor to beginning (position 0, not before prompt)
					for i := 0; i < cursorPos; i++ {
						fmt.Print("\b")
					}
					cursorPos = 0
				case "ctrl-e":
					// Move cursor to end
					for i := cursorPos; i < len(currentInput); i++ {
						fmt.Print(string(currentInput[i]))
					}
					cursorPos = len(currentInput)
				case "ctrl-w":
					// Delete word backward
					if cursorPos > 0 {
						// Find start of word
						newPos := cursorPos - 1
						for newPos > 0 && currentInput[newPos] == ' ' {
							newPos--
						}
						for newPos > 0 && currentInput[newPos-1] != ' ' {
							newPos--
						}
						newInput := currentInput[:newPos] + currentInput[cursorPos:]
						state.SetInput(newInput)
						cursorPos = newPos
						clearPromptLine()
						fmt.Print("Enter text: " + newInput)
						for i := len(newInput); i > cursorPos; i-- {
							fmt.Print("\b")
						}
					}
				case "ctrl-k":
					// Kill to end of line
					newInput := currentInput[:cursorPos]
					state.SetInput(newInput)
					clearPromptLine()
					fmt.Print("Enter text: " + newInput)
				case "ctrl-u":
					// Kill entire line
					state.SetInput("")
					cursorPos = 0
					clearPromptLine()
					fmt.Print("Enter text: ")
				case "alt-f":
					// Move forward one word
					inputLen := len(currentInput)
					if cursorPos < inputLen {
						// Skip current word
						for cursorPos < inputLen && currentInput[cursorPos] != ' ' {
							fmt.Print(string(currentInput[cursorPos]))
							cursorPos++
						}
						// Skip spaces
						for cursorPos < inputLen && currentInput[cursorPos] == ' ' {
							fmt.Print(string(currentInput[cursorPos]))
							cursorPos++
						}
					}
				case "alt-b":
					// Move backward one word
					if cursorPos > 0 {
						// Skip spaces
						for cursorPos > 0 && currentInput[cursorPos-1] == ' ' {
							fmt.Print("\b")
							cursorPos--
						}
						// Skip word
						for cursorPos > 0 && currentInput[cursorPos-1] != ' ' {
							fmt.Print("\b")
							cursorPos--
						}
					}
				case "char":
					slog.Debug("Adding character to input", "char", string(action.char))
					newInput := currentInput[:cursorPos] + string(action.char) + currentInput[cursorPos:]
					state.SetInput(newInput)
					slog.Debug("Current input buffer", "buffer", newInput)
					// Print character and rest of line
					fmt.Print(newInput[cursorPos:])
					cursorPos++
					// Move cursor back to position
					for i := len(newInput); i > cursorPos; i-- {
						fmt.Print("\b")
					}
				}
			}
		}
	}()

	// wait for shutdown signal
	select {
	case <-sigChan:
		fmt.Println("\nReceived shutdown signal, exiting...")
	case <-shutdownChan:
		fmt.Println("\nReceived Ctrl-C shutdown, exiting...")
	case <-ctx.Done():
		fmt.Println("\nContext cancelled, exiting...")
	}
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
