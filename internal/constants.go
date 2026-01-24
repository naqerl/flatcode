// Package internal provides shared constants and internal utilities for the OpenCode CLI client.
//
// This package contains control character constants, ANSI escape sequences, UI strings,
// and event filtering rules used throughout the application.
package internal

// Control characters
const (
	CharReturn     = '\r'
	CharNewline    = '\n'
	CharBackspace  = 127
	CharBackspace2 = 8
	CharCtrlC      = 3
	CharCtrlA      = 1
	CharCtrlE      = 5
	CharCtrlW      = 23
	CharCtrlK      = 11
	CharCtrlU      = 21
	CharEscape     = 27
)

// ANSI sequences
const (
	AnsiClearLine = "\033[K"
	AnsiMoveStart = "\r"
	AnsiBackspace = "\b"
)

// UI strings
const (
	PromptPrefix = "Enter text: "
	AppTitle     = "OpenCode CLI Client"
	ConnectMsg   = "Connecting to OpenCode server..."
	ShutdownMsg  = "\nReceived shutdown signal, exiting..."
	CtrlCMsg     = "\nReceived Ctrl-C shutdown, exiting..."
	ContextMsg   = "\nContext cancelled, exiting..."
)

// Emoji icons
const (
	IconFile       = "📝"
	IconTool       = "🔧"
	IconPermission = "🔐"
	IconCheck      = "✅"
	IconThinking   = "🤔"
)

// Event filtering - events that are considered "noise" in non-verbose mode
var NoiseEvents = map[string]bool{
	"message.part.updated": true,
	"session.updated":      true,
	"session.idle":         true,
	"session.status":       true,
	"server.connected":     true,
	"server.heartbeat":     true,
	"session.diff":         true, // handled separately
	"mock":                 true,
}
