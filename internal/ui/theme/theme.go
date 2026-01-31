// Package theme provides terminal theme-based color definitions and styles
// for the flatcode UI. All colors adapt to the user's terminal theme settings.
package theme

import (
	"image/color"
	"os"

	"charm.land/lipgloss/v2"
)

// lightDark is a helper function that chooses colors based on terminal background
var lightDark = lipgloss.LightDark(lipgloss.HasDarkBackground(os.Stdin, os.Stdout))

// getColor returns the appropriate color based on terminal theme
func getColor(light, dark string) color.Color {
	return lightDark(lipgloss.Color(light), lipgloss.Color(dark))
}

// Terminal ANSI colors (0-15) that respect user's terminal theme
var TerminalColors = []color.Color{
	lipgloss.Color("1"),  // Red
	lipgloss.Color("2"),  // Green
	lipgloss.Color("3"),  // Yellow
	lipgloss.Color("4"),  // Blue
	lipgloss.Color("5"),  // Magenta
	lipgloss.Color("6"),  // Cyan
	lipgloss.Color("9"),  // Bright Red
	lipgloss.Color("10"), // Bright Green
	lipgloss.Color("11"), // Bright Yellow
	lipgloss.Color("12"), // Bright Blue
	lipgloss.Color("13"), // Bright Magenta
	lipgloss.Color("14"), // Bright Cyan
}

// ToColor returns a consistent terminal color for a given string (author name, agent name, etc.)
func ToColor(s string) color.Color {
	if s == "" {
		return TerminalColors[0] // Default color
	}
	// Simple hash-based selection for consistency
	hash := 0
	for _, c := range s {
		hash = int(c) + (hash << 6) + (hash << 16) - hash
	}
	idx := (hash & 0x7FFFFFFF) % len(TerminalColors)
	return TerminalColors[idx]
}

// Colors defines the color palette that adapts to terminal theme settings.
// Colors are selected based on whether the terminal uses a light or dark theme.
var Colors = struct {
	// Status bar colors
	StatusForeground color.Color
	StatusBackground color.Color

	// Message header foreground colors only (no backgrounds)
	UserHeaderForeground color.Color // Color for [YOU] header
	LLMHeaderForeground  color.Color // Color for [agent-name] header
	ToolHeaderForeground color.Color // Color for [tool:name] header

	// Picker colors - distinct from message colors
	PickerTitleFg color.Color
	PickerTitleBg color.Color
}{
	// Use theme-aware colors that adapt to terminal
	StatusForeground: getColor("#666666", "#999999"),
	StatusBackground: getColor("#F0F0F0", "#1A1A1A"),

	// Headers use distinct colors (blue for user, green for LLM, orange for tools)
	UserHeaderForeground: getColor("#1565C0", "#90CAF9"), // Blue
	LLMHeaderForeground:  getColor("#2E7D32", "#81C784"), // Green
	ToolHeaderForeground: getColor("#E65100", "#FF9800"), // Orange

	// Picker uses purple theme (distinct from message colors)
	PickerTitleFg: getColor("#FFFFFF", "#FFFFFF"),
	PickerTitleBg: getColor("#7B1FA2", "#9C27B0"),
}

// Styles provides pre-configured lipgloss styles for common UI elements.
// These styles use the Colors palette and can be used directly throughout
// the application.
var Styles = struct {
	StatusLine          lipgloss.Style
	StatusAgent         lipgloss.Style // Agent in status bar: LLM color + status background
	UserHeader          lipgloss.Style // Only colors the [YOU] header
	LLMHeader           lipgloss.Style // Only colors the [agent-name] header
	ToolHeader          lipgloss.Style // Only colors the [tool:name] header
	PickerTitle         lipgloss.Style
	PickerSelectedTitle lipgloss.Style
}{
	StatusLine: lipgloss.NewStyle().
		Foreground(Colors.StatusForeground).
		Background(Colors.StatusBackground),

	// Agent in status bar - combines LLM foreground with status background
	StatusAgent: lipgloss.NewStyle().
		Foreground(Colors.LLMHeaderForeground).
		Background(Colors.StatusBackground).
		Bold(true),

	// Headers only - foreground color, no background
	UserHeader: lipgloss.NewStyle().
		Foreground(Colors.UserHeaderForeground).
		Bold(true),

	LLMHeader: lipgloss.NewStyle().
		Foreground(Colors.LLMHeaderForeground).
		Bold(true),

	ToolHeader: lipgloss.NewStyle().
		Foreground(Colors.ToolHeaderForeground).
		Bold(true),

	PickerTitle: lipgloss.NewStyle().
		Foreground(Colors.PickerTitleFg).
		Background(Colors.PickerTitleBg).
		Padding(0, 1),

	PickerSelectedTitle: lipgloss.NewStyle().
		Foreground(Colors.PickerTitleFg).
		Background(Colors.PickerTitleBg).
		Padding(0, 1).
		Bold(true),
}
