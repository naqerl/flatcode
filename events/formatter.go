package events

import (
	"encoding/json"
	"fmt"
	"strings"

	"opencode-flat/internal"
	"opencode-flat/session"
)

// FormatForDisplay converts an event to a display string
func FormatForDisplay(evt map[string]any, verbose bool, state *session.SharedState) string {
	eventType := evt["type"]

	// Handle error and info messages from goroutines
	if eventType == TypeError || eventType == TypeInfo {
		if props, ok := GetMapProp(evt, "properties"); ok {
			if msg, ok := GetStringProp(props, "message"); ok {
				return msg
			}
		}
		return ""
	}

	// Handle session.diff - show file changes
	if eventType == TypeSessionDiff {
		return formatDiffEvent(evt, verbose)
	}

	// Handle permission.asked - show tool call requests
	if eventType == TypePermissionAsked {
		return formatPermissionAsked(evt, verbose)
	}

	// Handle permission.replied - show permission replies
	if eventType == TypePermissionReplied {
		return formatPermissionReplied(evt)
	}

	// Handle message.updated - show completed messages
	if eventType == TypeMessageUpdated {
		return formatMessageUpdated(evt, state)
	}

	// Handle message.part.updated - only shown in verbose mode
	if eventType == TypeMessagePartUpdate && verbose {
		return formatMessagePartUpdate(evt)
	}

	// Default format for other events
	return fmt.Sprintf("Got event %s", evt["type"])
}

func formatDiffEvent(evt map[string]any, verbose bool) string {
	props, ok := GetMapProp(evt, "properties")
	if !ok {
		return ""
	}

	diff, ok := GetArrayProp(props, "diff")
	if !ok || len(diff) == 0 {
		return ""
	}

	eventLine := fmt.Sprintf("%s %d file(s) modified", internal.IconFile, len(diff))
	if verbose {
		for _, d := range diff {
			if fileDiff, ok := d.(map[string]any); ok {
				file := fileDiff["file"]
				additions := fileDiff["additions"]
				deletions := fileDiff["deletions"]
				eventLine += fmt.Sprintf("\n  %s (+%v -%v)", file, additions, deletions)
			}
		}
	}
	return eventLine
}

func formatPermissionAsked(evt map[string]any, verbose bool) string {
	props, ok := GetMapProp(evt, "properties")
	if !ok {
		return ""
	}

	permission := props["permission"]
	var eventLine string

	if tool, ok := GetMapProp(props, "tool"); ok {
		callID := tool["callID"]
		eventLine = fmt.Sprintf("%s Tool call: %s (call: %s)", internal.IconTool, permission, callID)
	} else {
		eventLine = fmt.Sprintf("%s Permission requested: %s", internal.IconPermission, permission)
	}

	if metadata, ok := GetMapProp(props, "metadata"); ok && verbose {
		if metaJSON, err := json.MarshalIndent(metadata, "  ", "  "); err == nil {
			eventLine += "\n  " + string(metaJSON)
		}
	}

	return eventLine
}

func formatPermissionReplied(evt map[string]any) string {
	props, ok := GetMapProp(evt, "properties")
	if !ok {
		return ""
	}

	reply := props["reply"]
	return fmt.Sprintf("%s Permission: %s", internal.IconCheck, reply)
}

func formatMessageUpdated(evt map[string]any, state *session.SharedState) string {
	props, ok := GetMapProp(evt, "properties")
	if !ok {
		return ""
	}

	info, ok := GetMapProp(props, "info")
	if !ok {
		return ""
	}

	// Check if message is completed
	var isCompleted bool
	if timeData, ok := GetMapProp(info, "time"); ok {
		if completed, exists := timeData["completed"]; exists && completed != nil {
			isCompleted = true
		}
	}

	if !isCompleted {
		// Show thinking indicator for each reasoning block
		return internal.IconThinking + " thinking..."
	}

	// Get buffered content for completed message
	bufferedContent := state.GetMessageBuffer()

	// Extract final content from parts if available
	if parts, ok := GetArrayProp(info, "parts"); ok {
		var content strings.Builder
		for _, part := range parts {
			if partMap, ok := part.(map[string]interface{}); ok {
				if text, ok := partMap["text"].(string); ok {
					content.WriteString(text)
				}
			}
		}
		if content.Len() > 0 {
			state.ClearMessageBuffer()
			return content.String()
		}
	}

	if bufferedContent != "" {
		state.ClearMessageBuffer()
		return bufferedContent
	}

	// Skip empty messages
	return ""
}

func formatMessagePartUpdate(evt map[string]any) string {
	props, ok := GetMapProp(evt, "properties")
	if !ok {
		return ""
	}

	if delta, ok := GetStringProp(props, "delta"); ok {
		return "Message part: " + delta
	}

	return ""
}
