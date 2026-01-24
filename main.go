package main

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"opencode-flat/client"
	"opencode-flat/config"
	"opencode-flat/events"
	"opencode-flat/internal"
	"opencode-flat/session"

	"golang.org/x/term"
)

func moveToLineStart() {
	fmt.Print(internal.AnsiMoveStart)
}

func clearLine() {
	fmt.Print(internal.AnsiClearLine)
}

func clearPromptLine() {
	moveToLineStart()
	clearLine()
}

func restorePromptLine(input string) {
	fmt.Printf("%s%s%s%s", internal.AnsiMoveStart, internal.AnsiClearLine, internal.PromptPrefix, input)
}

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
				if r == internal.CharReturn || r == internal.CharNewline {
					select {
					case inputChan <- inputAction{actionType: "submit"}:
					case <-ctx.Done():
						slog.Debug("Input reader shutting down on context cancel")
						return
					}
				} else if r == internal.CharBackspace || r == internal.CharBackspace2 { // backspace
					select {
					case inputChan <- inputAction{char: 0}: // special marker for backspace
					case <-ctx.Done():
						slog.Debug("Input reader shutting down on context cancel")
						return
					}
				} else if r == internal.CharCtrlC { // Ctrl-C
					close(shutdownChan)
				} else if r == internal.CharCtrlA { // Ctrl-A (beginning of line)
					inputChan <- inputAction{actionType: "ctrl-a"}
				} else if r == internal.CharCtrlE { // Ctrl-E (end of line)
					inputChan <- inputAction{actionType: "ctrl-e"}
				} else if r == internal.CharCtrlW { // Ctrl-W (delete word backward)
					inputChan <- inputAction{actionType: "ctrl-w"}
				} else if r == internal.CharCtrlK { // Ctrl-K (kill to end of line)
					inputChan <- inputAction{actionType: "ctrl-k"}
				} else if r == internal.CharCtrlU { // Ctrl-U (kill entire line)
					inputChan <- inputAction{actionType: "ctrl-u"}
				} else if r == internal.CharEscape { // ESC - potential Alt sequence or arrow keys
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
		fmt.Print(internal.PromptPrefix)
		for {
			select {
			case <-ctx.Done():
				slog.Debug("Display coordinator shutting down")
				return
			case evt := <-eventChan:
				currentInput := state.GetInput()

				// Filter out noise events unless verbose mode is enabled
				eventType, _ := evt["type"].(string)

				if !cfg.VerboseEvents && internal.NoiseEvents[eventType] {
					// Skip these events in non-verbose mode, but still process message.part.updated for buffering
					if eventType == events.TypeMessagePartUpdate {
						events.HandleMessagePartUpdate(evt, state)
					}
					// Skip displaying
					continue
				}

				// Format the event for display
				eventLine := events.FormatForDisplay(evt, cfg.VerboseEvents, state)

				if eventLine != "" {
					// For multi-line messages, print each line properly
					lines := strings.Split(eventLine, "\n")
					for _, line := range lines {
						clearPromptLine()
						fmt.Println(line)
					}
					restorePromptLine(currentInput)
				} else {
					// Skip displaying empty event lines (like buffered deltas)
					clearPromptLine()
					restorePromptLine(currentInput)
				}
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
					activeSession := state.GetActiveSession()
					if activeSession != nil {
						// Send message asynchronously (silently - response will come via events)
						err := session.SendMessage(ctx, c, activeSession.Id, text, cwd)
						if err != nil {
							eventChan <- events.CreateErrorEvent("Error sending message", err)
						}
					} else {
						eventChan <- events.CreateInfoEvent("No active session")
					}

					state.SetInput("")
					cursorPos = 0
					fmt.Print(internal.PromptPrefix)
				case "backspace":
					slog.Debug("Backspace action")
					if cursorPos > 0 {
						newInput := currentInput[:cursorPos-1] + currentInput[cursorPos:]
						state.SetInput(newInput)
						cursorPos--
						clearPromptLine()
						fmt.Print(internal.PromptPrefix + newInput)
						// Move cursor back to position
						for i := len(newInput); i > cursorPos; i-- {
							fmt.Print(internal.AnsiBackspace)
						}
					}
				case "ctrl-c":
					slog.Debug("Ctrl-C received, exiting")
					fmt.Print("\r\n")
					close(shutdownChan)
				case "left":
					// Move cursor left (but not before position 0)
					if cursorPos > 0 {
						fmt.Print(internal.AnsiBackspace)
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
						fmt.Print(internal.AnsiBackspace)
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
						fmt.Print(internal.PromptPrefix + newInput)
						for i := len(newInput); i > cursorPos; i-- {
							fmt.Print(internal.AnsiBackspace)
						}
					}
				case "ctrl-k":
					// Kill to end of line
					newInput := currentInput[:cursorPos]
					state.SetInput(newInput)
					clearPromptLine()
					fmt.Print(internal.PromptPrefix + newInput)
				case "ctrl-u":
					// Kill entire line
					state.SetInput("")
					cursorPos = 0
					clearPromptLine()
					fmt.Print(internal.PromptPrefix)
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
							fmt.Print(internal.AnsiBackspace)
							cursorPos--
						}
						// Skip word
						for cursorPos > 0 && currentInput[cursorPos-1] != ' ' {
							fmt.Print(internal.AnsiBackspace)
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
						fmt.Print(internal.AnsiBackspace)
					}
				}
			}
		}
	}()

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
