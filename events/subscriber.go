package events

import (
	"bufio"
	"context"

	"opencode-flat/client"
	"opencode-flat/session"
)

// Subscribe connects to the SSE event stream and forwards events to the channel
func Subscribe(ctx context.Context, c *client.ClientWithResponses, state *session.SharedState, events chan<- map[string]any) {
	// Wait for session to be ready
	if err := state.WaitForReady(ctx); err != nil {
		events <- CreateErrorEvent("Failed to wait for session", err)
		return
	}

	resp, err := c.EventSubscribe(ctx, nil)
	if err != nil {
		events <- CreateErrorEvent("Failed to subscribe to events", err)
		return
	}
	defer resp.Body.Close()

	// Read events from the response stream
	scanner := bufio.NewScanner(resp.Body)
	// Increase buffer size to handle large AI responses (10MB max)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 10*1024*1024)
	for {
		select {
		case <-ctx.Done():
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					events <- CreateErrorEvent("Error reading events", err)
				}
				return
			}
			line := scanner.Text()
			if event := ParseSSE(line); event != nil {
				// Filter events by active session
				select {
				case events <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}
