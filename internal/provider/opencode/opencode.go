package opencode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ai-shift/flatcode/internal/provider"
	"github.com/ai-shift/flatcode/internal/provider/opencode/client"
)

// messageBuffer accumulates text chunks for a message being streamed
type messageBuffer struct {
	messageID string
	content   strings.Builder
	agent     string // Agent name from message.updated event
}

// Provider implements the provider.AgentProvider interface for OpenCode
type Provider struct {
	client          *client.ClientWithResponses
	session         *client.Session
	sessionMu       sync.RWMutex // Protects session field
	agent           *provider.AgentInfo
	agentMu         sync.RWMutex // Protects agent field
	model           *modelInfo
	modelMu         sync.RWMutex // Protects model field
	events          chan provider.AgentEvent
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	serverURL       string
	messageBuffer   *messageBuffer // Accumulates message chunks
	messageBufferMu sync.Mutex     // Protects messageBuffer
	pendingAgent    string         // Agent from message.updated, used when buffer is created
}

// modelInfo stores the essential model information we need
type modelInfo struct {
	ID           string
	Name         string
	ProviderID   string
	ProviderName string
	ContextLimit float32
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

	// Start event subscription
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		p.subscribeToEvents()
	}()

	return nil
}

// SendMessage sends a user message to the agent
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

	// Add model information if a model is selected
	p.modelMu.RLock()
	if p.model != nil {
		bodyData["model"] = map[string]interface{}{
			"modelID":    p.model.ID,
			"providerID": p.model.ProviderID,
		}
	}
	p.modelMu.RUnlock()

	// Add agent information if an agent is selected
	p.agentMu.RLock()
	if p.agent != nil {
		bodyData["agent"] = p.agent.Name
	}
	p.agentMu.RUnlock()

	bodyJSON, err := json.Marshal(bodyData)
	if err != nil {
		return fmt.Errorf("marshaling message: %w", err)
	}

	_, err = p.client.SessionPromptAsyncWithBodyWithResponse(p.ctx, session.Id, nil, "application/json", bytes.NewReader(bodyJSON))
	if err != nil {
		return fmt.Errorf("sending message: %w", err)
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

// ListSessions returns all available sessions in the current working directory
func (p *Provider) ListSessions(ctx context.Context) ([]provider.SessionInfo, error) {
	if p.client == nil {
		return nil, fmt.Errorf("client not ready")
	}

	// Get current working directory
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("getting current directory: %w", err)
	}

	resp, err := p.client.SessionListWithResponse(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}

	if resp.JSON200 == nil {
		return nil, fmt.Errorf("failed to list sessions: status %d", resp.StatusCode())
	}

	sessions := make([]provider.SessionInfo, 0)
	for _, s := range *resp.JSON200 {
		// Filter sessions by current working directory
		if s.Directory == cwd {
			sessions = append(sessions, provider.SessionInfo{
				ID:        s.Id,
				Title:     s.Title,
				Directory: "[to be implemented]",
				CreatedAt: time.Unix(int64(s.Time.Created), 0),
				UpdatedAt: time.Unix(int64(s.Time.Updated), 0),
			})
		}
	}

	return sessions, nil
}

// SetSession switches to an existing session by ID and returns message history
func (p *Provider) SetSession(ctx context.Context, sessionID string) ([]provider.MessageInfo, error) {
	// TODO: Impossible state that should be resolved BEFORE using the sturct i.e. in Init method or so
	if p.client == nil {
		return nil, fmt.Errorf("client not ready")
	}

	// Get the session
	getResp, err := p.client.SessionGetWithResponse(ctx, sessionID, nil)
	if err != nil {
		return nil, fmt.Errorf("getting session: %w", err)
	}

	if getResp.JSON200 == nil {
		return nil, fmt.Errorf("failed to get session: status %d", getResp.StatusCode())
	}

	// Set the current session
	p.sessionMu.Lock()
	p.session = getResp.JSON200
	p.sessionMu.Unlock()

	// Get message history
	msgResp, err := p.client.SessionMessagesWithResponse(ctx, sessionID, nil)
	if err != nil {
		return nil, fmt.Errorf("getting messages: %w", err)
	}

	if msgResp.JSON200 == nil {
		return nil, fmt.Errorf("failed to get messages: status %d", msgResp.StatusCode())
	}

	// Fetch session diff once for all patch parts
	sessionDiffResp, _ := p.client.SessionDiffWithResponse(ctx, sessionID, nil)
	var sessionFileDiffs []client.FileDiff
	if sessionDiffResp != nil && sessionDiffResp.JSON200 != nil {
		sessionFileDiffs = *sessionDiffResp.JSON200
	}

	// Convert messages to MessageInfo
	messages := make([]provider.MessageInfo, 0, len(*msgResp.JSON200))

	// Get current primary agent name
	p.agentMu.RLock()
	primaryAgent := ""
	if p.agent != nil {
		primaryAgent = p.agent.Name
	}
	p.agentMu.RUnlock()

	// Extract model info from the most recent assistant message from the primary agent
	for i := len(*msgResp.JSON200) - 1; i >= 0; i-- {
		m := (*msgResp.JSON200)[i]
		if assistantMsg, err := m.Info.AsAssistantMessage(); err == nil {
			// Only use messages from the primary agent, not subagents
			if primaryAgent != "" && assistantMsg.Agent != primaryAgent {
				slog.Debug("SetSession: skipping message from subagent", "agent", assistantMsg.Agent, "primary", primaryAgent)
				continue
			}
			if assistantMsg.ModelID != "" && assistantMsg.ProviderID != "" {
				p.modelMu.Lock()
				p.model = &modelInfo{
					ID:         assistantMsg.ModelID,
					ProviderID: assistantMsg.ProviderID,
				}
				p.modelMu.Unlock()
				slog.Debug("SetSession: extracted model from primary agent message", "modelID", assistantMsg.ModelID, "providerID", assistantMsg.ProviderID, "agent", assistantMsg.Agent)
				break // Use the most recent one
			}
		}
	}

	for _, m := range *msgResp.JSON200 {
		// Try to get message info as UserMessage first, then AssistantMessage
		var msgID, role, agentName string

		if userMsg, err := m.Info.AsUserMessage(); err == nil {
			msgID = userMsg.Id
			role = userMsg.Role
			agentName = userMsg.Agent
		} else if assistantMsg, err := m.Info.AsAssistantMessage(); err == nil {
			msgID = assistantMsg.Id
			role = assistantMsg.Role
			agentName = assistantMsg.Agent
		} else {
			// Skip messages we can't parse
			continue
		}

		// Process all parts and build content representation
		var textContent strings.Builder
		var messageDiffs []provider.DiffData
		for _, part := range m.Parts {
			// Unmarshal to check the type field first
			var partType struct {
				Type string `json:"type"`
			}
			partJSON, _ := json.Marshal(part)
			json.Unmarshal(partJSON, &partType)

			switch partType.Type {
			case "text":
				if textPart, err := part.AsTextPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString(textPart.Text)
				}
			case "tool":
				if toolPart, err := part.AsToolPart(); err == nil {
					// Build tool call representation with title and command/description
					var title, command string

					// Try to get tool state details
					stateJSON, _ := json.Marshal(toolPart.State)
					var stateMap map[string]interface{}
					if err := json.Unmarshal(stateJSON, &stateMap); err == nil {
						// Get title
						if t, ok := stateMap["title"].(string); ok && t != "" {
							title = t
						}
						// Get input data
						if input, ok := stateMap["input"].(map[string]interface{}); ok {
							// Get command
							if cmd, ok := input["command"].(string); ok && cmd != "" {
								command = cmd
							}
							// Get description if no command
							if command == "" {
								if desc, ok := input["description"].(string); ok && desc != "" {
									command = desc
								}
							}
						}
					}

					// Format content as: title | command (for compatibility with formatToolDisplay)
					var content string
					if title != "" && command != "" {
						content = fmt.Sprintf("%s | command: %s", title, command)
					} else if title != "" {
						content = title
					} else if command != "" {
						content = fmt.Sprintf("command: %s", command)
					}

					// Add tool call as separate message so it gets its own formatting
					messages = append(messages, provider.MessageInfo{
						ID:       toolPart.Id,
						Role:     role,
						Content:  content,
						ToolName: toolPart.Tool,
						Agent:    agentName,
					})
				}
			case "step-start":
				// Skip step start markers
				continue
			case "step-finish":
				// Skip step finish markers
				continue
			case "reasoning":
				if reasoningPart, err := part.AsReasoningPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString(fmt.Sprintf("[Reasoning: %s]", reasoningPart.Text))
				}
			case "file":
				if filePart, err := part.AsFilePart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					if filePart.Filename != nil {
						textContent.WriteString(fmt.Sprintf("[File: %s]", *filePart.Filename))
					} else {
						textContent.WriteString("[File]")
					}
				}
			case "agent":
				if agentPart, err := part.AsAgentPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString(fmt.Sprintf("[Agent: %s]", agentPart.Name))
				}
			case "retry":
				if retryPart, err := part.AsRetryPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString(fmt.Sprintf("[Retry attempt %.0f]", retryPart.Attempt))
				}
			case "patch":
				if _, err := part.AsPatchPart(); err == nil {
					// Use pre-fetched session diff data - don't add text content
					// The diffs will be rendered separately by the UI
					if len(sessionFileDiffs) > 0 {
						diffData := provider.DiffData{
							Files: make([]provider.FileDiff, 0, len(sessionFileDiffs)),
						}
						for _, fd := range sessionFileDiffs {
							diffData.Files = append(diffData.Files, provider.FileDiff{
								File:      fd.File,
								Before:    fd.Before,
								After:     fd.After,
								Additions: int(fd.Additions),
								Deletions: int(fd.Deletions),
							})
						}
						messageDiffs = append(messageDiffs, diffData)
					}
					// Skip adding patch text - diffs will be rendered separately
				}
			case "snapshot":
				if _, err := part.AsSnapshotPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString("[Snapshot]")
				}
			case "compaction":
				if _, err := part.AsCompactionPart(); err == nil {
					if textContent.Len() > 0 {
						textContent.WriteString("\n")
					}
					textContent.WriteString("[Compaction]")
				}
			default:
				// Unknown part type, skip
			}
		}

		// Only add text content message if there's actual content
		if textContent.Len() > 0 {
			messages = append(messages, provider.MessageInfo{
				ID:      msgID,
				Role:    role,
				Content: textContent.String(),
				Diffs:   messageDiffs,
				Agent:   agentName,
			})
		}
	}

	return messages, nil
}

// Close closes the provider and cleans up resources
func (p *Provider) Close() error {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	return nil
}

// Agent returns the current agent info
func (p *Provider) Agent() *provider.AgentInfo {
	p.agentMu.RLock()
	defer p.agentMu.RUnlock()

	if p.agent == nil {
		return nil
	}
	return &provider.AgentInfo{
		Name:        p.agent.Name,
		Description: p.agent.Description,
		Color:       p.agent.Color,
	}
}

// ListAgents returns all available agents
func (p *Provider) ListAgents(ctx context.Context) ([]provider.AgentInfo, error) {
	if p.client == nil {
		return nil, fmt.Errorf("client not ready")
	}

	resp, err := p.client.AppAgentsWithResponse(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing agents: %w", err)
	}

	if resp.JSON200 == nil {
		return nil, fmt.Errorf("failed to list agents: status %d", resp.StatusCode())
	}

	agents := make([]provider.AgentInfo, 0)
	for _, a := range *resp.JSON200 {
		// Skip hidden agents
		if a.Hidden != nil && *a.Hidden {
			continue
		}

		agentInfo := provider.AgentInfo{
			Name: a.Name,
		}
		if a.Description != nil {
			agentInfo.Description = *a.Description
		}
		if a.Color != nil {
			agentInfo.Color = *a.Color
		}
		agents = append(agents, agentInfo)
	}

	return agents, nil
}

// SetAgent switches to an agent by name
func (p *Provider) SetAgent(ctx context.Context, agentName string) error {
	// List all agents to validate the agent exists
	agents, err := p.ListAgents(ctx)
	if err != nil {
		return fmt.Errorf("listing agents: %w", err)
	}

	var selectedAgent *provider.AgentInfo
	for _, a := range agents {
		if a.Name == agentName {
			selectedAgent = &a
			break
		}
	}

	if selectedAgent == nil {
		return fmt.Errorf("agent not found: %s", agentName)
	}

	// Update the current agent
	p.agentMu.Lock()
	p.agent = selectedAgent
	p.agentMu.Unlock()

	// Clear the current model when switching agents
	p.modelMu.Lock()
	p.model = nil
	p.modelMu.Unlock()

	return nil
}

// ListModels returns all available models from authenticated (connected) providers
func (p *Provider) ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	if p.client == nil {
		return nil, fmt.Errorf("client not ready")
	}

	resp, err := p.client.ProviderListWithResponse(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing providers: %w", err)
	}

	if resp.JSON200 == nil {
		return nil, fmt.Errorf("failed to list providers: status %d", resp.StatusCode())
	}

	// Build a set of connected (authenticated) provider IDs
	connectedProviders := make(map[string]bool)
	for _, providerID := range resp.JSON200.Connected {
		connectedProviders[providerID] = true
	}

	models := make([]provider.ModelInfo, 0)
	for _, providerData := range resp.JSON200.All {
		providerID := providerData.Id
		// Only include models from authenticated providers
		if !connectedProviders[providerID] {
			continue
		}
		providerName := providerData.Name
		for modelID, modelData := range providerData.Models {
			modelName := modelData.Id
			if modelData.Name != "" {
				modelName = modelData.Name
			}
			models = append(models, provider.ModelInfo{
				ModelID:      modelID,
				ProviderID:   providerID,
				Name:         modelName,
				ProviderName: providerName,
			})
		}
	}

	return models, nil
}

// SetModel switches to a model by provider/model slug
func (p *Provider) SetModel(ctx context.Context, providerID, modelID string) error {
	if p.client == nil {
		return fmt.Errorf("client not ready")
	}

	// Get providers to find the full model data
	resp, err := p.client.ProviderListWithResponse(ctx, nil)
	if err != nil {
		return fmt.Errorf("listing providers: %w", err)
	}

	if resp.JSON200 == nil {
		return fmt.Errorf("failed to list providers: status %d", resp.StatusCode())
	}

	// Find the model in the provider list
	var selectedModel *modelInfo
	for _, providerData := range resp.JSON200.All {
		if providerData.Id == providerID {
			if model, ok := providerData.Models[modelID]; ok {
				modelName := model.Id
				if model.Name != "" {
					modelName = model.Name
				}
				selectedModel = &modelInfo{
					ID:           modelID,
					Name:         modelName,
					ProviderID:   providerID,
					ProviderName: providerData.Id,
					ContextLimit: model.Limit.Context,
				}
				break
			}
		}
	}

	if selectedModel == nil {
		return fmt.Errorf("model not found: %s/%s", providerID, modelID)
	}

	// Update the current model
	p.modelMu.Lock()
	p.model = selectedModel
	p.modelMu.Unlock()

	return nil
}

// CurrentModel returns the currently selected model
func (p *Provider) CurrentModel() *provider.ModelInfo {
	p.modelMu.RLock()
	defer p.modelMu.RUnlock()

	if p.model == nil {
		return nil
	}
	return &provider.ModelInfo{
		ModelID:      p.model.ID,
		ProviderID:   p.model.ProviderID,
		Name:         p.model.Name,
		ProviderName: p.model.ProviderName,
	}
}

// ListCommands returns all available slash commands
func (p *Provider) ListCommands(ctx context.Context) ([]provider.CommandInfo, error) {
	if p.client == nil {
		return nil, fmt.Errorf("client not ready")
	}

	resp, err := p.client.CommandListWithResponse(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing commands: %w", err)
	}

	if resp.JSON200 == nil {
		return nil, fmt.Errorf("failed to list commands: status %d", resp.StatusCode())
	}

	// Get current agent to filter commands
	p.agentMu.RLock()
	currentAgent := ""
	if p.agent != nil {
		currentAgent = p.agent.Name
	}
	p.agentMu.RUnlock()

	commands := make([]provider.CommandInfo, 0, len(*resp.JSON200))
	for _, cmd := range *resp.JSON200 {
		// Filter commands by current agent
		// If command has an agent specified, only show it if it matches current agent
		// If command has no agent specified, show it for all agents (global commands)
		if cmd.Agent != nil && *cmd.Agent != "" && *cmd.Agent != currentAgent {
			slog.Debug("ListCommands: skipping command for different agent", "command", cmd.Name, "commandAgent", *cmd.Agent, "currentAgent", currentAgent)
			continue
		}

		cmdInfo := provider.CommandInfo{
			Name: cmd.Name,
		}
		if cmd.Description != nil {
			cmdInfo.Description = *cmd.Description
		}
		cmdInfo.Hints = cmd.Hints
		commands = append(commands, cmdInfo)
	}

	return commands, nil
}

// ExecuteCommand executes a slash command by name asynchronously
// Events are sent to indicate start and completion of command execution
func (p *Provider) ExecuteCommand(ctx context.Context, commandName string, arguments []string) {
	// Send start event immediately
	p.events <- provider.AgentEvent{
		Type: provider.EventTypeCommandStart,
		Data: provider.CommandStartData{Command: commandName},
	}

	// Execute command asynchronously
	go func() {
		if p.client == nil {
			p.events <- provider.AgentEvent{
				Type: provider.EventTypeCommandComplete,
				Data: provider.CommandCompleteData{
					Command: commandName,
					Error:   "client not ready",
				},
			}
			return
		}

		session, err := p.getOrCreateSession(ctx)
		if err != nil {
			p.events <- provider.AgentEvent{
				Type: provider.EventTypeCommandComplete,
				Data: provider.CommandCompleteData{
					Command: commandName,
					Error:   fmt.Sprintf("getting or creating session: %v", err),
				},
			}
			return
		}

		// Join arguments into a single string
		argsStr := ""
		if len(arguments) > 0 {
			argsStr = strings.Join(arguments, " ")
		}

		body := client.SessionCommandJSONRequestBody{
			Command:   commandName,
			Arguments: argsStr,
		}

		_, err = p.client.SessionCommandWithResponse(ctx, session.Id, nil, body)
		if err != nil {
			p.events <- provider.AgentEvent{
				Type: provider.EventTypeCommandComplete,
				Data: provider.CommandCompleteData{
					Command: commandName,
					Error:   fmt.Sprintf("executing command: %v", err),
				},
			}
			return
		}

		// Send success event
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeCommandComplete,
			Data: provider.CommandCompleteData{Command: commandName},
		}
	}()
}

func (p *Provider) subscribeToEvents() {
	resp, err := p.client.EventSubscribe(p.ctx, nil)
	if err != nil {
		slog.Error("could not subscribe to events", "with", err)
		p.events <- provider.AgentEvent{
			Type: provider.EventTypeError,
			Data: provider.ErrorData{Error: fmt.Sprintf("subscribing to events: %v", err)},
		}
		return
	}
	defer resp.Body.Close()
	slog.Info("subscribed to opencode events")

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		select {
		case <-p.ctx.Done():
			slog.Info("stopping listening to events", "reason", "context done")
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					msg := fmt.Sprintf("reading events: %v", err)
					slog.Error(msg)
					p.events <- provider.AgentEvent{
						Type: provider.EventTypeError,
						Data: provider.ErrorData{Error: msg},
					}
				}
				return
			}
			line := scanner.Text()
			slog.Debug("received sse event", "raw", line)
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

// ignoredEvents are events that are explicitly ignored (not errors)
var ignoredEvents = map[string]bool{
	"server.heartbeat":     true,
	"file.watcher.updated": true,
	"session.created":      true,
	"session.idle":         true,
	"session.error":        true,
	"question.rejected":    true,
}

// parseEvent parses an SSE event line and returns a structured event.
// Returns an error for malformed events or unknown event types.
func (p *Provider) parseEvent(line string) (provider.AgentEvent, error) {
	// Log raw event for debugging (truncated for readability)
	if len(line) > 200 {
		slog.Debug("parsing event", "raw", line[:200]+"...")
	} else {
		slog.Debug("parsing event", "raw", line)
	}

	// Skip empty lines (SSE keep-alive or event boundaries)
	if line == "" {
		return provider.AgentEvent{}, nil
	}

	if !strings.HasPrefix(line, "data: ") {
		return provider.AgentEvent{}, fmt.Errorf("event parsing: line does not start with 'data: '")
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		// Empty data payload is valid in SSE, just skip it
		return provider.AgentEvent{}, nil
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(jsonData), &event); err != nil {
		return provider.AgentEvent{}, fmt.Errorf("event parsing: unmarshaling JSON: %w", err)
	}

	eventType, ok := event["type"].(string)
	if !ok || eventType == "" {
		return provider.AgentEvent{}, fmt.Errorf("event parsing: missing or invalid 'type' field")
	}

	properties, _ := event["properties"].(map[string]any)

	p.sessionMu.RLock()
	currentSession := p.session
	p.sessionMu.RUnlock()

	// If no session is active, don't publish any events
	if currentSession == nil {
		slog.Debug("ignoring event: no active session", "type", eventType)
		return provider.AgentEvent{}, nil
	}

	// Check if event belongs to current session
	if eventSessionID, ok := properties["sessionID"].(string); ok {
		if eventSessionID != currentSession.Id {
			// Event is from a different session, ignore it silently
			slog.Debug("ignoring event: different session", "type", eventType, "session", eventSessionID)
			return provider.AgentEvent{}, nil
		}
	}

	// Check if this is an explicitly ignored event type
	if ignoredEvents[eventType] {
		slog.Debug("ignoring event: known ignored type", "type", eventType)
		return provider.AgentEvent{}, nil
	}

	switch eventType {
	case "message.part.updated":
		return p.handleMessagePartUpdated(properties)
	case "message.updated":
		return p.handleMessageUpdated(properties)
	case "message.part.added":
		return p.handleMessagePartAdded(properties)
	case "session.diff":
		// Skip session.diff events during idle to avoid duplicate patches
		// Patches are already shown during message streaming
		return provider.AgentEvent{}, nil
	case "permission.asked":
		return p.handlePermissionAsked(properties)
	case "tool.execute":
		return p.handleToolExecute(properties)
	case "agent.cycle":
		return provider.AgentEvent{
			Type: provider.EventTypeStatus,
			Data: provider.StatusData{Status: "Agent cycle"},
		}, nil
	case "session.status":
		return p.handleSessionStatus(properties)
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
	case "question.asked":
		return p.handleQuestionAsked(properties)
	default:
		return provider.AgentEvent{}, fmt.Errorf("event parsing: unknown event type: %s", eventType)
	}
}

// handleMessageUpdated processes message.updated events
func (p *Provider) handleMessageUpdated(properties map[string]any) (provider.AgentEvent, error) {
	// Validate properties structure
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("message.updated: missing properties")
	}

	// Extract agent from info and store it for when the buffer is created
	info, ok := properties["info"].(map[string]any)
	if !ok {
		return provider.AgentEvent{}, fmt.Errorf("message.updated: missing or invalid 'info' field")
	}

	agent, ok := info["agent"].(string)
	if !ok || agent == "" {
		return provider.AgentEvent{}, fmt.Errorf("message.updated: missing or invalid 'info.agent' field")
	}

	p.messageBufferMu.Lock()
	p.pendingAgent = agent
	// Also update existing buffer if it exists
	if p.messageBuffer != nil {
		p.messageBuffer.agent = agent
	}
	p.messageBufferMu.Unlock()

	// Extract model info from assistant messages (only from primary agent)
	if modelID, ok := info["modelID"].(string); ok && modelID != "" {
		if providerID, ok := info["providerID"].(string); ok && providerID != "" {
			// Check if this is from the primary agent
			p.agentMu.RLock()
			primaryAgent := ""
			if p.agent != nil {
				primaryAgent = p.agent.Name
			}
			p.agentMu.RUnlock()

			if primaryAgent != "" && agent != primaryAgent {
				slog.Debug("message.updated: skipping model from subagent", "agent", agent, "primary", primaryAgent)
			} else {
				p.modelMu.Lock()
				p.model = &modelInfo{
					ID:         modelID,
					ProviderID: providerID,
					// Name will be populated later when we fetch the model list
				}
				p.modelMu.Unlock()
				slog.Debug("message.updated: stored model from primary agent", "modelID", modelID, "providerID", providerID, "agent", agent)
			}
		}
	}

	slog.Debug("message.updated: stored agent", "agent", agent)
	return provider.AgentEvent{}, nil
}

// handleMessagePartAdded processes message.part.added events
func (p *Provider) handleMessagePartAdded(properties map[string]any) (provider.AgentEvent, error) {
	// This event type is used for signaling but carries no data
	// Validate that properties exist but don't require specific fields
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("message.part.added: missing properties")
	}

	slog.Debug("message.part.added: event received")
	return provider.AgentEvent{
		Type: provider.EventTypeMessagePart,
		Data: provider.MessagePartData{},
	}, nil
}

// handlePermissionAsked processes permission.asked events
func (p *Provider) handlePermissionAsked(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("permission.asked: missing properties")
	}

	// Validate required fields
	id, ok := properties["id"].(string)
	if !ok || id == "" {
		return provider.AgentEvent{}, fmt.Errorf("permission.asked: missing or invalid 'id' field")
	}

	permission, ok := properties["permission"].(string)
	if !ok || permission == "" {
		return provider.AgentEvent{}, fmt.Errorf("permission.asked: missing or invalid 'permission' field")
	}

	data := provider.PermissionRequestData{
		ID:       id,
		Type:     permission,
		Metadata: make(map[string]string),
	}

	// Extract optional patterns
	if patterns, ok := properties["patterns"].([]any); ok {
		data.Resources = make([]string, 0, len(patterns))
		for _, p := range patterns {
			if s, ok := p.(string); ok {
				data.Resources = append(data.Resources, s)
			}
		}
	}

	// Store OpenCode-specific fields in metadata
	if sessionID, ok := properties["sessionID"].(string); ok {
		data.Metadata["sessionID"] = sessionID
	}
	if tool, ok := properties["tool"].(map[string]any); ok {
		if msgID, ok := tool["messageID"].(string); ok {
			data.Metadata["tool.messageID"] = msgID
		}
		if callID, ok := tool["callID"].(string); ok {
			data.Metadata["tool.callID"] = callID
		}
	}

	slog.Debug("permission.asked: parsed successfully", "id", id, "permission", permission)
	return provider.AgentEvent{
		Type: provider.EventTypePermissionRequest,
		Data: data,
	}, nil
}

// handleToolExecute processes tool.execute events
func (p *Provider) handleToolExecute(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("tool.execute: missing properties")
	}

	name, ok := properties["name"].(string)
	if !ok || name == "" {
		return provider.AgentEvent{}, fmt.Errorf("tool.execute: missing or invalid 'name' field")
	}

	slog.Debug("tool.execute: parsed successfully", "name", name)
	return provider.AgentEvent{
		Type: provider.EventTypeToolCall,
		Data: provider.ToolCallData{Name: name},
	}, nil
}

// handleSessionStatus processes session.status events
func (p *Provider) handleSessionStatus(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("session.status: missing properties")
	}

	status, ok := properties["status"].(map[string]any)
	if !ok {
		return provider.AgentEvent{}, fmt.Errorf("session.status: missing or invalid 'status' field")
	}

	statusType, ok := status["type"].(string)
	if !ok || statusType == "" {
		return provider.AgentEvent{}, fmt.Errorf("session.status: missing or invalid 'status.type' field")
	}

	slog.Debug("session.status: parsed successfully", "status", statusType)
	return provider.AgentEvent{
		Type: provider.EventTypeStatus,
		Data: provider.StatusData{Status: statusType},
	}, nil
}

// handleQuestionAsked processes question.asked events
func (p *Provider) handleQuestionAsked(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("question.asked: missing properties")
	}

	// Validate required fields
	id, ok := properties["id"].(string)
	if !ok || id == "" {
		return provider.AgentEvent{}, fmt.Errorf("question.asked: missing or invalid 'id' field")
	}

	data := provider.QuestionAskedData{
		ID:      id,
		Context: make(map[string]string),
	}

	// Extract questions array (required)
	questions, ok := properties["questions"].([]any)
	if !ok || len(questions) == 0 {
		return provider.AgentEvent{}, fmt.Errorf("question.asked: missing or empty 'questions' field")
	}

	firstQuestion, ok := questions[0].(map[string]any)
	if !ok {
		return provider.AgentEvent{}, fmt.Errorf("question.asked: invalid 'questions[0]' format")
	}

	// Extract question text (required)
	question, ok := firstQuestion["question"].(string)
	if !ok || question == "" {
		return provider.AgentEvent{}, fmt.Errorf("question.asked: missing or invalid 'questions[0].question' field")
	}
	data.Prompt = question

	// Extract optional header
	if header, ok := firstQuestion["header"].(string); ok {
		data.Header = header
	}

	// Extract options
	if options, ok := firstQuestion["options"].([]any); ok {
		data.Options = make([]provider.QuestionOption, 0, len(options))
		for _, opt := range options {
			optMap, ok := opt.(map[string]any)
			if !ok {
				slog.Warn("question.asked: skipping invalid option format")
				continue
			}

			option := provider.QuestionOption{}
			if label, ok := optMap["label"].(string); ok {
				option.Label = label
			}
			if desc, ok := optMap["description"].(string); ok {
				option.Description = desc
			}
			data.Options = append(data.Options, option)
		}
	}

	// Store OpenCode-specific context
	if sessionID, ok := properties["sessionID"].(string); ok {
		data.Context["sessionID"] = sessionID
	}
	if tool, ok := properties["tool"].(map[string]any); ok {
		if msgID, ok := tool["messageID"].(string); ok {
			data.Context["tool.messageID"] = msgID
		}
		if callID, ok := tool["callID"].(string); ok {
			data.Context["tool.callID"] = callID
		}
	}

	slog.Debug("question.asked: parsed successfully", "id", id, "prompt", question)
	return provider.AgentEvent{
		Type: provider.EventTypeQuestionAsked,
		Data: data,
	}, nil
}

// handleMessagePartUpdated processes message part events and accumulates content
// until step-finish is received, then returns the complete message
func (p *Provider) handleMessagePartUpdated(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("message.part.updated: missing properties")
	}

	part, ok := properties["part"].(map[string]any)
	if !ok {
		// Try to handle legacy format with direct content
		if content, ok := properties["content"].(string); ok {
			slog.Debug("message.part.updated: using legacy format with direct content")
			return provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{Content: content},
			}, nil
		}
		return provider.AgentEvent{}, fmt.Errorf("message.part.updated: missing or invalid 'part' field")
	}

	partType, ok := part["type"].(string)
	if !ok || partType == "" {
		return provider.AgentEvent{}, fmt.Errorf("message.part.updated: missing or invalid 'part.type' field")
	}

	messageID, _ := part["messageID"].(string)

	switch partType {
	case "step-start":
		// Start accumulating a new message
		p.messageBufferMu.Lock()
		p.messageBuffer = &messageBuffer{
			messageID: messageID,
			agent:     p.pendingAgent, // Use pending agent if available
		}
		p.pendingAgent = "" // Clear pending agent after use
		p.messageBufferMu.Unlock()
		slog.Debug("message.part.updated: started message buffer", "messageID", messageID)
		return provider.AgentEvent{}, nil

	case "text":
		// Accumulate text delta
		p.messageBufferMu.Lock()
		defer p.messageBufferMu.Unlock()

		if p.messageBuffer == nil {
			// No buffer, create one
			p.messageBuffer = &messageBuffer{
				messageID: messageID,
				agent:     p.pendingAgent, // Use pending agent if available
			}
			p.pendingAgent = "" // Clear pending agent after use
		}

		// Delta is optional - some text parts just signal existence without content
		if delta, ok := properties["delta"].(string); ok {
			p.messageBuffer.content.WriteString(delta)
		}
		return provider.AgentEvent{}, nil

	case "step-finish":
		// Message is complete, return accumulated content
		p.messageBufferMu.Lock()
		buffer := p.messageBuffer
		p.messageBuffer = nil
		p.messageBufferMu.Unlock()

		if buffer != nil {
			slog.Debug("message.part.updated: message complete", "messageID", messageID, "contentLength", buffer.content.Len())
			return provider.AgentEvent{
				Type: provider.EventTypeMessageComplete,
				Data: provider.MessagePartData{
					Content:   buffer.content.String(),
					Agent:     buffer.agent,
					MessageID: messageID,
					IsDelta:   false,
				},
			}, nil
		}
		slog.Warn("message.part.updated: step-finish received but no buffer exists")
		return provider.AgentEvent{
			Type: provider.EventTypeMessageComplete,
			Data: provider.MessagePartData{},
		}, nil

	case "patch":
		// Patch parts are handled via session.diff events, ignore here
		return provider.AgentEvent{}, nil

	case "tool":
		// Tool call - extract tool name and return event
		toolName, ok := part["tool"].(string)
		if !ok || toolName == "" {
			return provider.AgentEvent{}, fmt.Errorf("message.part.updated: missing or invalid 'part.tool' field")
		}

		partID, _ := part["id"].(string)
		var agentName string
		if info, ok := properties["info"].(map[string]any); ok {
			if agent, ok := info["agent"].(string); ok {
				agentName = agent
			}
		}

		// Extract tool details from state
		var toolDetails strings.Builder
		var diffs []provider.DiffData
		var status string
		var hasInput bool
		if state, ok := part["state"].(map[string]any); ok {
			// Get status
			if s, ok := state["status"].(string); ok {
				status = s
				toolDetails.WriteString(fmt.Sprintf("status: %s", status))
			}
			// Get input/command
			if input, ok := state["input"].(map[string]any); ok && len(input) > 0 {
				hasInput = true
				// Debug: log all input keys for edit tool
				if toolName == "edit" || toolName == "write" {
					slog.Debug("edit tool input keys", "tool", toolName, "keys", func() []string {
						keys := make([]string, 0, len(input))
						for k := range input {
							keys = append(keys, k)
						}
						return keys
					}())
					// Try different possible path keys
					for _, key := range []string{"filePath", "path", "file", "filepath"} {
						if filePath, ok := input[key].(string); ok && filePath != "" {
							toolDetails.WriteString(fmt.Sprintf(" | file: %s", filePath))
							slog.Debug("found file path", "key", key, "path", filePath)
							break
						}
					}
				}
				if command, ok := input["command"].(string); ok && command != "" {
					toolDetails.WriteString(fmt.Sprintf(" | command: %s", command))
				} else if description, ok := input["description"].(string); ok && description != "" {
					toolDetails.WriteString(fmt.Sprintf(" | %s", description))
				}
				// For edit tool, extract file diff
				if toolName == "edit" || toolName == "write" {
					if oldString, ok := input["oldString"].(string); ok && oldString != "" {
						if newString, ok := input["newString"].(string); ok {
							// Create a simple diff representation
							diffs = append(diffs, provider.DiffData{
								Files: []provider.FileDiff{
									{
										File:   "edited file",
										Before: oldString,
										After:  newString,
									},
								},
							})
						}
					}
				}
			}
			// Get title if available
			if title, ok := state["title"].(string); ok && title != "" {
				toolDetails.WriteString(fmt.Sprintf(" | %s", title))
			}
		}

		// Filter tools by status: only print completed, ignore running/pending, fail on others
		switch status {
		case "completed":
			// Proceed with printing
		case "running", "pending":
			// Ignore these statuses
			slog.Debug("message.part.updated: skipping tool with non-completed status", "tool", toolName, "status", status)
			return provider.AgentEvent{}, nil
		default:
			// Fail on any other status
			return provider.AgentEvent{}, fmt.Errorf("message.part.updated: unexpected tool status: %s", status)
		}

		// Skip tools without input data
		if !hasInput {
			slog.Debug("message.part.updated: skipping tool without input", "tool", toolName)
			return provider.AgentEvent{}, nil
		}

		// Flush any accumulated message content before the tool call
		p.messageBufferMu.Lock()
		var flushedContent string
		if p.messageBuffer != nil && p.messageBuffer.content.Len() > 0 {
			flushedContent = p.messageBuffer.content.String()
			p.messageBuffer.content.Reset() // Clear the buffer but keep it for post-tool content
		}
		p.messageBufferMu.Unlock()

		// If there's content to flush, send it to the event channel first
		if flushedContent != "" {
			slog.Debug("message.part.updated: flushing buffer before tool", "tool", toolName, "contentLength", len(flushedContent), "order", 1)
			p.events <- provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{
					Content:   flushedContent,
					Agent:     agentName,
					MessageID: messageID,
				},
			}
		}

		slog.Debug("message.part.updated: tool event", "tool", toolName, "agent", agentName, "order", 2)
		return provider.AgentEvent{
			Type: provider.EventTypeMessagePart,
			Data: provider.MessagePartData{
				Tool:        toolName,
				Agent:       agentName,
				PartID:      partID,
				ToolDetails: toolDetails.String(),
				Diffs:       diffs,
				MessageID:   messageID,
			},
		}, nil

	default:
		return provider.AgentEvent{}, fmt.Errorf("message.part.updated: unknown part type: %s", partType)
	}
}

// handleSessionDiff processes session.diff events and extracts file diffs
func (p *Provider) handleSessionDiff(properties map[string]any) (provider.AgentEvent, error) {
	if properties == nil {
		return provider.AgentEvent{}, fmt.Errorf("session.diff: missing properties")
	}

	diffData, ok := properties["diff"].([]any)
	if !ok {
		return provider.AgentEvent{}, fmt.Errorf("session.diff: missing or invalid 'diff' field")
	}

	files := make([]provider.FileDiff, 0, len(diffData))
	for i, item := range diffData {
		diffItem, ok := item.(map[string]any)
		if !ok {
			slog.Warn("session.diff: skipping invalid diff item", "index", i)
			continue
		}

		fileDiff := provider.FileDiff{}

		// File path is required
		file, ok := diffItem["file"].(string)
		if !ok || file == "" {
			slog.Warn("session.diff: skipping diff item without file path", "index", i)
			continue
		}
		fileDiff.File = file

		if before, ok := diffItem["before"].(string); ok {
			fileDiff.Before = before
		}
		if after, ok := diffItem["after"].(string); ok {
			fileDiff.After = after
		}
		if additions, ok := diffItem["additions"].(float64); ok {
			fileDiff.Additions = int(additions)
		}
		if deletions, ok := diffItem["deletions"].(float64); ok {
			fileDiff.Deletions = int(deletions)
		}

		files = append(files, fileDiff)
	}

	slog.Debug("session.diff: parsed successfully", "fileCount", len(files))
	return provider.AgentEvent{
		Type: provider.EventTypeDiff,
		Data: provider.DiffData{Files: files},
	}, nil
}

// RespondToPermission responds to a permission request from the agent
// response should be "once", "always", or "reject"
func (p *Provider) RespondToPermission(ctx context.Context, permissionID string, response string) error {
	if p.client == nil {
		return fmt.Errorf("client not ready")
	}

	session, err := p.getOrCreateSession(ctx)
	if err != nil {
		return fmt.Errorf("getting or creating session: %w", err)
	}

	// Map string response to client type
	var resp client.PermissionRespondJSONBodyResponse
	switch response {
	case "once":
		resp = client.Once
	case "always":
		resp = client.Always
	case "reject":
		resp = client.Reject
	default:
		return fmt.Errorf("invalid response type: %s", response)
	}

	body := client.PermissionRespondJSONRequestBody{
		Response: resp,
	}

	_, err = p.client.PermissionRespondWithResponse(ctx, session.Id, permissionID, nil, body)
	if err != nil {
		return fmt.Errorf("sending permission response: %w", err)
	}

	return nil
}
