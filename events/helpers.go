package events

import (
	"fmt"

	"opencode-flat/session"
)

// CreateErrorEvent creates a standardized error event
func CreateErrorEvent(message string, err error) map[string]any {
	return map[string]any{
		"type": "error",
		"properties": map[string]any{
			"message": fmt.Sprintf("%s: %v", message, err),
		},
	}
}

// CreateInfoEvent creates a standardized info event
func CreateInfoEvent(message string) map[string]any {
	return map[string]any{
		"type": "info",
		"properties": map[string]any{
			"message": message,
		},
	}
}

// GetStringProp safely extracts a string property from a map
func GetStringProp(props map[string]any, key string) (string, bool) {
	if val, ok := props[key].(string); ok {
		return val, true
	}
	return "", false
}

// GetMapProp safely extracts a map property from a map
func GetMapProp(props map[string]any, key string) (map[string]any, bool) {
	if val, ok := props[key].(map[string]any); ok {
		return val, true
	}
	return nil, false
}

// GetArrayProp safely extracts an array property from a map
func GetArrayProp(props map[string]any, key string) ([]interface{}, bool) {
	if val, ok := props[key].([]interface{}); ok {
		return val, true
	}
	return nil, false
}

// HandleMessagePartUpdate processes message.part.updated events for buffering
func HandleMessagePartUpdate(evt map[string]any, state *session.SharedState) {
	if props, ok := GetMapProp(evt, "properties"); ok {
		if part, ok := GetMapProp(props, "part"); ok {
			if messageID, ok := GetStringProp(part, "messageID"); ok {
				if delta, ok := GetStringProp(props, "delta"); ok {
					state.AppendMessageDelta(messageID, delta)
				}
			}
		}
	}
}
