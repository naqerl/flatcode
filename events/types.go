// Package events provides event handling for the OpenCode CLI client.
//
// This package handles Server-Sent Events (SSE) subscription, parsing, and formatting.
// It processes events from the OpenCode server and formats them for terminal display.
package events

// Event type constants
const (
	TypeError             = "error"
	TypeInfo              = "info"
	TypeSessionDiff       = "session.diff"
	TypePermissionAsked   = "permission.asked"
	TypePermissionReplied = "permission.replied"
	TypeMessageUpdated    = "message.updated"
	TypeMessagePartUpdate = "message.part.updated"
)
