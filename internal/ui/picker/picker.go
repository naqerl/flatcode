package picker

import (
	tea "charm.land/bubbletea/v2"
)

// Item represents a selectable item in the picker
type Item interface {
	Title() string
	Description() string
	ID() string
}

// Result represents the selection result
type Result struct {
	ID    string
	Title string
}

// Picker is the abstract interface for item selection
type Picker interface {
	// Init initializes the picker
	Init() tea.Cmd

	// Update handles messages and updates the picker
	Update(msg tea.Msg) (Picker, tea.Cmd)

	// View renders the picker UI
	View() tea.View

	// SetItems updates the available items
	SetItems(items []Item)

	// GetResult returns the selected item (nil if none selected)
	GetResult() *Result

	// IsDone returns true when selection is complete or cancelled
	IsDone() bool
}

// New is the public constructor function variable that will be assigned
// to the private implementation constructor in listpicker.go
var New func(title string, width, height int) Picker
