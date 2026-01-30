package opencode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ai-shift/flatcode/client"
	"github.com/ai-shift/flatcode/internal/provider"
)

// Provider implements the provider.AgentProvider interface for OpenCode
type Provider struct {
	client    *client.ClientWithResponses
	session   *client.Session
	sessionMu sync.RWMutex // Protects session field
	events    chan provider.AgentEvent
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	serverURL string
}

// NewProvider creates a new OpenCode provider
func NewProvider(serverURL string) *Provider {
	return &Provider{
		events:    make(chan provider.AgentEvent, 100),
		serverURL: serverURL,
	}
}

// Init initializes the OpenCode provider
func (p *Provider) Init(ctx context.Context) error {
	p.ctx, p.cancel = context.WithCancel(ctx)

	c, err := client.NewClientWithResponses(p.serverURL)
	if err != nil {
		return fmt.Errorf("creating client: %w", err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting cwd: %w", err)
	}

	p.client = c

	p.wg.Go(func() { p.listSessions(cwd) })
	// Small delay to ensure session is selected before subscribing to events
	// This prevents race conditions where events arrive before session is ready
	time.Sleep(100 * time.Millisecond)
	p.wg.Go(p.subscribeToEvents)

	return nil
}

// SendMessage sends a user message to the agent asynchronously
func (p *Provider) SendMessage(ctx context.Context, text string) error {
	if p.client == nil {
		return fmt.Errorf("client not ready")
	}

	p.sessionMu.RLock()
	session := p.session
	p.sessionMu.RUnlock()

	if session == nil {
		return fmt.Errorf("session not ready")
	}

	bodyData := map[string]interface{}{
		"parts": []map[string]interface{}{
			{"text": text, "type": "text"},
		},
	}
	bodyJSON, err := json.Marshal(bodyData)
	if err != nil {
		return fmt.Errorf("marshaling message: %w", err)
	}

	// Send message asynchronously to not block the UI
	p.wg.Go(func() {
		// Use SessionPromptAsync which returns immediately without waiting for response
		resp, err := p.client.SessionPromptAsyncWithBody(p.ctx, session.Id, nil, "application/json", bytes.NewReader(bodyJSON))
		if err != nil {
			p.events <- provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("sending message: %v", err)},
			}
			return
		}
		defer resp.Body.Close()

		p.events <- provider.AgentEvent{
			Type: provider.EventTypeStatus,
			Data: provider.StatusData{Status: fmt.Sprintf("Sent (Status: %d)", resp.StatusCode)},
		}
	})

	return nil
}

// Events returns the event channel
func (p *Provider) Events() <-chan provider.AgentEvent {
	return p.events
}

// Session returns the current session info
func (p *Provider) Session() *provider.SessionInfo {
	p.sessionMu.RLock()
	defer p.sessionMu.RUnlock()

	if p.session == nil {
		return nil
	}
	return &provider.SessionInfo{
		ID:        p.session.Id,
		Title:     p.session.Title,
		Directory: p.session.Directory,
		CreatedAt: time.Unix(int64(p.session.Time.Created), 0),
		UpdatedAt: time.Unix(int64(p.session.Time.Updated), 0),
	}
}

// Close closes the provider and cleans up resources
func (p *Provider) Close() error {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	return nil
}

func (p *Provider) listSessions(directory string) {

	resp, err := p.client.SessionListWithResponse(p.ctx, &client.SessionListParams{
		Directory: &directory,
	})
	if err != nil {
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeError,
			Data: provider.ErrorData{Error: fmt.Sprintf("listing sessions: %v", err)},
		}
		return
	}

	if resp.JSON200 == nil || len(*resp.JSON200) == 0 {
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeError,
			Data: provider.ErrorData{Error: "no sessions found for this directory"},
		}
		return
	}

	sessions := *resp.JSON200
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Time.Updated > sessions[j].Time.Updated
	})

	p.sessionMu.Lock()
	p.session = &sessions[0]
	p.sessionMu.Unlock()
	p.events <- provider.AgentEvent{
		Type: provider.EventTypeConnected,
		Data: provider.ConnectedData{Message: fmt.Sprintf("Selected session: %s (%s)", sessions[0].Title, sessions[0].Id)},
	}
}

func (p *Provider) subscribeToEvents() {

	time.Sleep(500 * time.Millisecond)

	resp, err := p.client.EventSubscribe(p.ctx, nil)
	if err != nil {
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeError,
			Data: provider.ErrorData{Error: fmt.Sprintf("subscribing to events: %v", err)},
		}
		return
	}
	defer resp.Body.Close()

	p.events <- provider.AgentEvent{
		Type: provider.EventTypeConnected,
		Data: provider.ConnectedData{Message: "Connected to event stream"},
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		select {
		case <-p.ctx.Done():
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					p.events <- provider.AgentEvent{
						Type: provider.EventTypeError,
						Data: provider.ErrorData{Error: fmt.Sprintf("reading events: %v", err)},
					}
				}
				return
			}
			line := scanner.Text()
			if event := p.parseEvent(line); event != nil {
				select {
				case p.events <- *event:
				case <-p.ctx.Done():
					return
				}
			}
		}
	}
}

func (p *Provider) parseEvent(line string) *provider.AgentEvent {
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

	return p.formatEvent(event)
}

func (p *Provider) formatEvent(event map[string]any) *provider.AgentEvent {
	eventType, _ := event["type"].(string)
	properties, _ := event["properties"].(map[string]any)

	switch eventType {
	case "message.part.updated":
		if content, ok := properties["content"].(string); ok {
			return &provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{Content: content},
			}
		}
		if part, ok := properties["part"].(map[string]any); ok {
			if tool, ok := part["tool"].(string); ok {
				return &provider.AgentEvent{
					Type: provider.EventTypeMessagePart,
					Data: provider.MessagePartData{Tool: tool},
				}
			}
		}
	case "message.updated":
		return &provider.AgentEvent{
			Type: provider.EventTypeMessageComplete,
			Data: nil,
		}
	case "message.part.added":
		return &provider.AgentEvent{
			Type: provider.EventTypeMessagePart,
			Data: provider.MessagePartData{},
		}
	case "session.diff":
		return &provider.AgentEvent{
			Type: provider.EventTypeDiff,
			Data: nil,
		}
	case "permission.asked":
		if msg, ok := properties["message"].(string); ok {
			return &provider.AgentEvent{
				Type: provider.EventTypePermissionRequest,
				Data: provider.PermissionRequestData{Message: msg},
			}
		}
	case "tool.execute":
		if name, ok := properties["name"].(string); ok {
			return &provider.AgentEvent{
				Type: provider.EventTypeToolCall,
				Data: provider.ToolCallData{Name: name},
			}
		}
	case "agent.cycle":
		return &provider.AgentEvent{
			Type: provider.EventTypeStatus,
			Data: provider.StatusData{Status: "Agent cycle"},
		}
	case "session.status":
		if status, ok := properties["status"].(map[string]any); ok {
			if statusType, ok := status["type"].(string); ok {
				return &provider.AgentEvent{
					Type: provider.EventTypeStatus,
					Data: provider.StatusData{Status: statusType},
				}
			}
		}
	case "session.updated":
		return &provider.AgentEvent{
			Type: provider.EventTypeSessionUpdated,
			Data: nil,
		}
	case "server.connected":
		return &provider.AgentEvent{
			Type: provider.EventTypeConnected,
			Data: provider.ConnectedData{Message: "Server connected"},
		}
	case "server.heartbeat", "file.watcher.updated":
		return nil
	}

	return &provider.AgentEvent{
		Type: provider.EventTypeStatus,
		Data: provider.StatusData{Status: eventType},
	}
}
