package events

import (
	"encoding/json"
	"strings"
)

// ParseSSE parses a Server-Sent Event line and returns the event data
func ParseSSE(line string) map[string]any {
	// SSE format: data: <json>
	if !strings.HasPrefix(line, "data: ") {
		return nil
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		return nil
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(jsonData), &event); err != nil {
		return nil
	}

	return event
}
