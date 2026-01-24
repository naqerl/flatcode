// Package terminal provides terminal I/O handling for the OpenCode CLI client.
//
// This package manages raw terminal input, cursor movement, and display coordination.
// It provides a Bash-like readline interface with keyboard shortcuts for text editing.
package terminal

import (
	"fmt"

	"opencode-flat/internal"
)

// MoveToLineStart moves cursor to the start of the line
func MoveToLineStart() {
	fmt.Print(internal.AnsiMoveStart)
}

// ClearLine clears from cursor to end of line
func ClearLine() {
	fmt.Print(internal.AnsiClearLine)
}

// ClearPromptLine clears the current prompt line
func ClearPromptLine() {
	MoveToLineStart()
	ClearLine()
}

// RestorePromptLine restores the prompt with the given input
func RestorePromptLine(input string) {
	fmt.Printf("%s%s%s%s", internal.AnsiMoveStart, internal.AnsiClearLine, internal.PromptPrefix, input)
}

// MoveCursorBack moves the cursor back n positions
func MoveCursorBack(n int) {
	for i := 0; i < n; i++ {
		fmt.Print(internal.AnsiBackspace)
	}
}

// MoveCursorForward moves the cursor forward by printing n characters from text
func MoveCursorForward(text string, n int) {
	for i := 0; i < n && i < len(text); i++ {
		fmt.Print(string(text[i]))
	}
}
