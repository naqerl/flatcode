package terminal

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"opencode-flat/client"
	"opencode-flat/events"
	"opencode-flat/internal"
	"opencode-flat/session"
)

// DisplayCoordinator handles terminal output and input processing
type DisplayCoordinator struct {
	cursorPos int
	verbose   bool
	apiClient *client.ClientWithResponses
	directory string
	eventOut  chan<- map[string]any
	ctx       context.Context
}

// NewDisplayCoordinator creates a new DisplayCoordinator
func NewDisplayCoordinator(verbose bool, c *client.ClientWithResponses, dir string) *DisplayCoordinator {
	return &DisplayCoordinator{
		verbose:   verbose,
		apiClient: c,
		directory: dir,
	}
}

// Start runs the display coordination loop
func (d *DisplayCoordinator) Start(ctx context.Context, eventChan <-chan map[string]any, inputChan <-chan InputAction, state *session.SharedState, eventOut chan<- map[string]any) {
	fmt.Print(internal.PromptPrefix)
	d.cursorPos = 0
	d.eventOut = eventOut
	d.ctx = ctx

	for {
		select {
		case <-ctx.Done():
			slog.Debug("Display coordinator shutting down")
			return
		case evt := <-eventChan:
			d.handleEvent(evt, state)
		case action := <-inputChan:
			d.handleInput(action, state)
		}
	}
}

func (d *DisplayCoordinator) handleEvent(evt map[string]any, state *session.SharedState) {
	currentInput := state.GetInput()

	// Filter out noise events unless verbose mode is enabled
	eventType, _ := evt["type"].(string)

	if !d.verbose && internal.NoiseEvents[eventType] {
		// Skip these events in non-verbose mode, but still process message.part.updated for buffering
		if eventType == events.TypeMessagePartUpdate {
			events.HandleMessagePartUpdate(evt, state)
		}
		// Skip displaying
		return
	}

	// Format the event for display
	eventLine := events.FormatForDisplay(evt, d.verbose, state)

	if eventLine != "" {
		// For multi-line messages, print each line properly
		lines := strings.Split(eventLine, "\n")
		for _, line := range lines {
			ClearPromptLine()
			fmt.Println(line)
		}
		RestorePromptLine(currentInput)
	} else {
		// Skip displaying empty event lines (like buffered deltas)
		ClearPromptLine()
		RestorePromptLine(currentInput)
	}

	// Restore cursor to its previous position
	if d.cursorPos < len(currentInput) {
		// Move cursor back from end to correct position
		MoveCursorBack(len(currentInput) - d.cursorPos)
	}
}

func (d *DisplayCoordinator) handleInput(action InputAction, state *session.SharedState) {
	currentInput := state.GetInput()

	switch action.ActionType {
	case "submit":
		d.handleSubmit(state)
	case "backspace":
		d.handleBackspace(state)
	case "ctrl-c":
		// Handled by input reader
		slog.Debug("Ctrl-C received, exiting")
		fmt.Print("\r\n")
	case "left":
		d.handleLeft()
	case "right":
		d.handleRight(currentInput)
	case "ctrl-a":
		d.handleCtrlA()
	case "ctrl-e":
		d.handleCtrlE(currentInput)
	case "ctrl-w":
		d.handleCtrlW(state)
	case "ctrl-k":
		d.handleCtrlK(state)
	case "ctrl-u":
		d.handleCtrlU(state)
	case "alt-f":
		d.handleAltF(currentInput)
	case "alt-b":
		d.handleAltB(currentInput)
	case "char":
		d.handleChar(action.Char, state)
	}
}

func (d *DisplayCoordinator) handleSubmit(state *session.SharedState) {
	slog.Debug("Submit action")
	fmt.Print("\r\n")
	text := state.GetInput()

	// Send message to OpenCode session
	activeSession := state.GetActiveSession()
	if activeSession != nil {
		// Send message asynchronously (silently - response will come via events)
		err := session.SendMessage(d.ctx, d.apiClient, activeSession.Id, text, d.directory)
		if err != nil {
			d.eventOut <- events.CreateErrorEvent("Error sending message", err)
		}
	} else {
		d.eventOut <- events.CreateInfoEvent("No active session")
	}

	state.SetInput("")
	d.cursorPos = 0
	fmt.Print(internal.PromptPrefix)
}

func (d *DisplayCoordinator) handleBackspace(state *session.SharedState) {
	slog.Debug("Backspace action")
	currentInput := state.GetInput()
	if d.cursorPos > 0 {
		newInput := currentInput[:d.cursorPos-1] + currentInput[d.cursorPos:]
		state.SetInput(newInput)
		d.cursorPos--
		ClearPromptLine()
		fmt.Print(internal.PromptPrefix + newInput)
		// Move cursor back to position
		MoveCursorBack(len(newInput) - d.cursorPos)
	}
}

func (d *DisplayCoordinator) handleLeft() {
	// Move cursor left (but not before position 0)
	if d.cursorPos > 0 {
		fmt.Print(internal.AnsiBackspace)
		d.cursorPos--
	}
}

func (d *DisplayCoordinator) handleRight(currentInput string) {
	// Move cursor right (but not past end of input)
	if d.cursorPos < len(currentInput) {
		fmt.Print(string(currentInput[d.cursorPos]))
		d.cursorPos++
	}
}

func (d *DisplayCoordinator) handleCtrlA() {
	// Move cursor to beginning (position 0, not before prompt)
	MoveCursorBack(d.cursorPos)
	d.cursorPos = 0
}

func (d *DisplayCoordinator) handleCtrlE(currentInput string) {
	// Move cursor to end
	MoveCursorForward(currentInput[d.cursorPos:], len(currentInput)-d.cursorPos)
	d.cursorPos = len(currentInput)
}

func (d *DisplayCoordinator) handleCtrlW(state *session.SharedState) {
	// Delete word backward
	currentInput := state.GetInput()
	if d.cursorPos > 0 {
		// Find start of word
		newPos := d.cursorPos - 1
		for newPos > 0 && currentInput[newPos] == ' ' {
			newPos--
		}
		for newPos > 0 && currentInput[newPos-1] != ' ' {
			newPos--
		}
		newInput := currentInput[:newPos] + currentInput[d.cursorPos:]
		state.SetInput(newInput)
		d.cursorPos = newPos
		ClearPromptLine()
		fmt.Print(internal.PromptPrefix + newInput)
		MoveCursorBack(len(newInput) - d.cursorPos)
	}
}

func (d *DisplayCoordinator) handleCtrlK(state *session.SharedState) {
	// Kill to end of line
	currentInput := state.GetInput()
	newInput := currentInput[:d.cursorPos]
	state.SetInput(newInput)
	ClearPromptLine()
	fmt.Print(internal.PromptPrefix + newInput)
}

func (d *DisplayCoordinator) handleCtrlU(state *session.SharedState) {
	// Kill entire line
	state.SetInput("")
	d.cursorPos = 0
	ClearPromptLine()
	fmt.Print(internal.PromptPrefix)
}

func (d *DisplayCoordinator) handleAltF(currentInput string) {
	// Move forward one word
	inputLen := len(currentInput)
	if d.cursorPos < inputLen {
		// Skip current word
		for d.cursorPos < inputLen && currentInput[d.cursorPos] != ' ' {
			fmt.Print(string(currentInput[d.cursorPos]))
			d.cursorPos++
		}
		// Skip spaces
		for d.cursorPos < inputLen && currentInput[d.cursorPos] == ' ' {
			fmt.Print(string(currentInput[d.cursorPos]))
			d.cursorPos++
		}
	}
}

func (d *DisplayCoordinator) handleAltB(currentInput string) {
	// Move backward one word
	if d.cursorPos > 0 {
		// Skip spaces
		for d.cursorPos > 0 && currentInput[d.cursorPos-1] == ' ' {
			fmt.Print(internal.AnsiBackspace)
			d.cursorPos--
		}
		// Skip word
		for d.cursorPos > 0 && currentInput[d.cursorPos-1] != ' ' {
			fmt.Print(internal.AnsiBackspace)
			d.cursorPos--
		}
	}
}

func (d *DisplayCoordinator) handleChar(char rune, state *session.SharedState) {
	slog.Debug("Adding character to input", "char", string(char))
	currentInput := state.GetInput()
	newInput := currentInput[:d.cursorPos] + string(char) + currentInput[d.cursorPos:]
	state.SetInput(newInput)
	slog.Debug("Current input buffer", "buffer", newInput)
	// Print character and rest of line
	fmt.Print(newInput[d.cursorPos:])
	d.cursorPos++
	// Move cursor back to position
	MoveCursorBack(len(newInput) - d.cursorPos)
}
