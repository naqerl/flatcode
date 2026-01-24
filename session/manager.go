package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"opencode-flat/client"
)

// ListAndSelectSession fetches sessions for the given directory and selects the most recent one
func ListAndSelectSession(ctx context.Context, c *client.ClientWithResponses, directory string, state *SharedState, events chan<- map[string]any) {
	resp, err := c.SessionListWithResponse(ctx, &client.SessionListParams{
		Directory: &directory,
	})
	if err != nil {
		events <- map[string]any{
			"type": "error",
			"properties": map[string]any{
				"message": fmt.Sprintf("Failed to list sessions: %v", err),
			},
		}
		return
	}

	if resp.JSON200 == nil || len(*resp.JSON200) == 0 {
		events <- map[string]any{
			"type": "info",
			"properties": map[string]any{
				"message": "No sessions found for this directory",
			},
		}
		return
	}

	sessions := *resp.JSON200
	events <- map[string]any{
		"type": "info",
		"properties": map[string]any{
			"message": fmt.Sprintf("Found %d session(s)", len(sessions)),
		},
	}

	// Sort by Time.Updated descending (most recent first)
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Time.Updated > sessions[j].Time.Updated
	})

	// Select the most recently updated session
	activeSession := sessions[0]
	state.SetActiveSession(&activeSession)
}

// SendMessage sends a user message to the active session
func SendMessage(ctx context.Context, c *client.ClientWithResponses, sessionID string, text string, directory string) error {
	bodyData := map[string]interface{}{
		"parts": []map[string]interface{}{
			{"text": text, "type": "text"},
		},
	}
	bodyJSON, err := json.Marshal(bodyData)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}

	params := &client.SessionPromptAsyncParams{
		Directory: &directory,
	}
	_, err = c.SessionPromptAsyncWithBodyWithResponse(ctx, sessionID, params, "application/json", bytes.NewReader(bodyJSON))
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}

	return nil
}
