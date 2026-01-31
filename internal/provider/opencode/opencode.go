package opencode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ai-shift/flatcode/internal/provider"
	"github.com/ai-shift/flatcode/internal/provider/opencode/client"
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
func New(serverURL string) *Provider {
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
	p.client = c

	return nil
}

// SendMessage sends a user message to the agent
// If it succeeds it emits EventTypeStatus with result status code
func (p *Provider) SendMessage(ctx context.Context, text string) error {
	if p.client == nil {
		return fmt.Errorf("client not ready")
	}

	session, err := p.getOrCreateSession(ctx)
	if err != nil {
		return fmt.Errorf("getting or creating session: %w", err)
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

	resp, err := p.client.SessionPromptAsyncWithBodyWithResponse(p.ctx, session.Id, nil, "application/json", bytes.NewReader(bodyJSON))
	if err != nil {
		return fmt.Errorf("sending message: %w", err)
	}

	p.events <- provider.AgentEvent{
		Type: provider.EventTypeStatus,
		Data: provider.StatusData{Status: fmt.Sprintf("Sent (Status: %d)", resp.StatusCode())},
	}

	return nil
}

// getOrCreateSession returns the current session or creates a new one if none exists
func (p *Provider) getOrCreateSession(ctx context.Context) (*client.Session, error) {
	// TODO: Session should be wrapped into own concurrency-safe type
	p.sessionMu.RLock()
	session := p.session
	p.sessionMu.RUnlock()

	if session != nil {
		return session, nil
	}

	// Need to create a new session
	p.sessionMu.Lock()
	defer p.sessionMu.Unlock()

	// Double-check after acquiring write lock
	if p.session != nil {
		return p.session, nil
	}

	// Create a new session
	createBody := client.SessionCreateJSONRequestBody{}
	createResp, err := p.client.SessionCreateWithResponse(ctx, nil, createBody)
	if err != nil {
		return nil, fmt.Errorf("creating session: %w", err)
	}

	if createResp.JSON200 == nil {
		return nil, fmt.Errorf("failed to create session: status %d", createResp.StatusCode())
	}

	p.session = createResp.JSON200
	return p.session, nil
}

// Events returns the event channel
func (p *Provider) Events() <-chan provider.AgentEvent {
	return p.events
}

// TODO: Value instead of pointer should be returned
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

func (p *Provider) subscribeToEvents() {
	resp, err := p.client.EventSubscribe(p.ctx, nil)
	if err != nil {
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeError,
			Data: provider.ErrorData{Error: fmt.Sprintf("subscribing to events: %v", err)},
		}
		return
	}
	defer resp.Body.Close()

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
			event, err := p.parseEvent(line)
			if err != nil {
				p.events <- provider.AgentEvent{
					Type: provider.EventTypeError,
					Data: provider.ErrorData{Error: fmt.Sprintf("parsing event: %v", err)},
				}
				continue
			}
			if event.Type != "" {
				select {
				case p.events <- event:
				case <-p.ctx.Done():
					return
				}
			}
		}
	}
}

func (p *Provider) parseEvent(line string) (provider.AgentEvent, error) {
	if !strings.HasPrefix(line, "data: ") {
		return provider.AgentEvent{}, fmt.Errorf("line does not start with 'data: '")
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		return provider.AgentEvent{}, fmt.Errorf("empty data after prefix")
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(jsonData), &event); err != nil {
		return provider.AgentEvent{}, fmt.Errorf("unmarshaling event: %w", err)
	}

	eventType, _ := event["type"].(string)
	properties, _ := event["properties"].(map[string]any)

	switch eventType {
	case "message.part.updated":
		if content, ok := properties["content"].(string); ok {
			return provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{Content: content},
			}, nil
		}
		if part, ok := properties["part"].(map[string]any); ok {
			if tool, ok := part["tool"].(string); ok {
				return provider.AgentEvent{
					Type: provider.EventTypeMessagePart,
					Data: provider.MessagePartData{Tool: tool},
				}, nil
			}
		}
	case "message.updated":
		return provider.AgentEvent{
			Type: provider.EventTypeMessageComplete,
			Data: nil,
		}, nil
	case "message.part.added":
		return provider.AgentEvent{
			Type: provider.EventTypeMessagePart,
			Data: provider.MessagePartData{},
		}, nil
	case "session.diff":
		return provider.AgentEvent{
			Type: provider.EventTypeDiff,
			Data: nil,
		}, nil
	case "permission.asked":
		if msg, ok := properties["message"].(string); ok {
			return provider.AgentEvent{
				Type: provider.EventTypePermissionRequest,
				Data: provider.PermissionRequestData{Message: msg},
			}, nil
		}
	case "tool.execute":
		if name, ok := properties["name"].(string); ok {
			return provider.AgentEvent{
				Type: provider.EventTypeToolCall,
				Data: provider.ToolCallData{Name: name},
			}, nil
		}
	case "agent.cycle":
		return provider.AgentEvent{
			Type: provider.EventTypeStatus,
			Data: provider.StatusData{Status: "Agent cycle"},
		}, nil
	case "session.status":
		if status, ok := properties["status"].(map[string]any); ok {
			if statusType, ok := status["type"].(string); ok {
				return provider.AgentEvent{
					Type: provider.EventTypeStatus,
					Data: provider.StatusData{Status: statusType},
				}, nil
			}
		}
	case "session.updated":
		return provider.AgentEvent{
			Type: provider.EventTypeSessionUpdated,
			Data: nil,
		}, nil
	case "server.connected":
		return provider.AgentEvent{
			Type: provider.EventTypeConnected,
			Data: provider.ConnectedData{Message: "Server connected"},
		}, nil
	case "server.heartbeat", "file.watcher.updated":
		return provider.AgentEvent{}, nil
	}

        // TODO: Default should be an error instead of silent ignoring
	return provider.AgentEvent{
		Type: provider.EventTypeStatus,
		Data: provider.StatusData{Status: eventType},
	}, nil
}
