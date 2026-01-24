package terminal

import (
	"bufio"
	"context"
	"log/slog"
	"os"

	"opencode-flat/internal"
)

// InputAction represents a user input action
type InputAction struct {
	ActionType string // "submit", "char", "backspace", "ctrl-c", "ctrl-a", etc.
	Char       rune
}

// StartInputReader reads from stdin in raw mode and sends actions to the channel
func StartInputReader(ctx context.Context, inputChan chan<- InputAction, shutdownChan chan<- struct{}) {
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
				case inputChan <- InputAction{ActionType: "submit"}:
				case <-ctx.Done():
					slog.Debug("Input reader shutting down on context cancel")
					return
				}
			} else if r == internal.CharBackspace || r == internal.CharBackspace2 { // backspace
				select {
				case inputChan <- InputAction{ActionType: "backspace"}:
				case <-ctx.Done():
					slog.Debug("Input reader shutting down on context cancel")
					return
				}
			} else if r == internal.CharCtrlC { // Ctrl-C
				close(shutdownChan)
			} else if r == internal.CharCtrlA { // Ctrl-A (beginning of line)
				inputChan <- InputAction{ActionType: "ctrl-a"}
			} else if r == internal.CharCtrlE { // Ctrl-E (end of line)
				inputChan <- InputAction{ActionType: "ctrl-e"}
			} else if r == internal.CharCtrlW { // Ctrl-W (delete word backward)
				inputChan <- InputAction{ActionType: "ctrl-w"}
			} else if r == internal.CharCtrlK { // Ctrl-K (kill to end of line)
				inputChan <- InputAction{ActionType: "ctrl-k"}
			} else if r == internal.CharCtrlU { // Ctrl-U (kill entire line)
				inputChan <- InputAction{ActionType: "ctrl-u"}
			} else if r == internal.CharEscape { // ESC - potential Alt sequence or arrow keys
				parseEscapeSequence(reader, inputChan)
			} else {
				inputChan <- InputAction{ActionType: "char", Char: r}
			}
		}
	}
}

func parseEscapeSequence(reader *bufio.Reader, inputChan chan<- InputAction) {
	r2, _, err := reader.ReadRune()
	if err != nil {
		return
	}

	if r2 == 'f' { // Alt-F (forward word)
		inputChan <- InputAction{ActionType: "alt-f"}
	} else if r2 == 'b' { // Alt-B (backward word)
		inputChan <- InputAction{ActionType: "alt-b"}
	} else if r2 == '[' { // Arrow keys start with ESC [
		r3, _, err := reader.ReadRune()
		if err != nil {
			return
		}
		if r3 == 'C' { // Right arrow
			inputChan <- InputAction{ActionType: "right"}
		} else if r3 == 'D' { // Left arrow
			inputChan <- InputAction{ActionType: "left"}
		} else {
			slog.Debug("Unknown arrow sequence", "code", int(r3))
		}
	} else {
		// Unknown escape sequence, ignore for now
		slog.Debug("Unknown escape sequence", "first", int(internal.CharEscape), "second", int(r2))
	}
}
