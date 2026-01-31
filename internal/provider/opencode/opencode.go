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
	contextUsed     int64
	contextUsedMu   sync.RWMutex // Protects contextUsed field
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

	// Get context limit from current model
	var contextLimit int64
	p.modelMu.RLock()
	if p.model != nil {
		contextLimit = int64(p.model.ContextLimit)
	}
	p.modelMu.RUnlock()

	// Get context usage
	p.contextUsedMu.RLock()
	contextUsed := p.contextUsed
	p.contextUsedMu.RUnlock()

	return &provider.SessionInfo{
		ID:           p.session.Id,
		Title:        p.session.Title,
		Directory:    p.session.Directory,
		CreatedAt:    time.Unix(int64(p.session.Time.Created), 0),
		UpdatedAt:    time.Unix(int64(p.session.Time.Updated), 0),
		ContextUsed:  contextUsed,
		ContextLimit: contextLimit,
	}
}

// GetSessionContextUsage returns the current context usage for the session
// by summing up tokens from all step-finish parts in the message history
func (p *Provider) GetSessionContextUsage(ctx context.Context) (int64, error) {
	p.sessionMu.RLock()
	session := p.session
	p.sessionMu.RUnlock()

	if session == nil {
		return 0, fmt.Errorf("no active session")
	}

	if p.client == nil {
		return 0, fmt.Errorf("client not ready")
	}

	// Get message history
	msgResp, err := p.client.SessionMessagesWithResponse(ctx, session.Id, nil)
	if err != nil {
		return 0, fmt.Errorf("getting messages: %w", err)
	}

	if msgResp.JSON200 == nil {
		return 0, fmt.Errorf("failed to get messages: status %d", msgResp.StatusCode())
	}

	// Sum up tokens from all step-finish parts
	var totalTokens int64
	for _, m := range *msgResp.JSON200 {
		for _, part := range m.Parts {
			// Try to unmarshal as StepFinishPart to get token info
			if finishPart, err := part.AsStepFinishPart(); err == nil {
				// Sum all token types: input + output + reasoning + cache read + cache write
				totalTokens += int64(finishPart.Tokens.Input)
				totalTokens += int64(finishPart.Tokens.Output)
				totalTokens += int64(finishPart.Tokens.Reasoning)
				totalTokens += int64(finishPart.Tokens.Cache.Read)
				totalTokens += int64(finishPart.Tokens.Cache.Write)
			}
		}
	}

	return totalTokens, nil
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

	// Convert messages to MessageInfo and calculate context usage
	messages := make([]provider.MessageInfo, 0, len(*msgResp.JSON200))
	var totalTokens int64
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
					// Build limited tool call representation (no output, no tool name - it's in the header)
					var toolDetails strings.Builder

					// Try to get tool state details (title only, status is always "completed")
					stateJSON, _ := json.Marshal(toolPart.State)
					var stateMap map[string]interface{}
					if err := json.Unmarshal(stateJSON, &stateMap); err == nil {
						if title, ok := stateMap["title"].(string); ok && title != "" {
							toolDetails.WriteString(title)
						}
					}

					// Add tool call as separate message so it gets its own formatting
					messages = append(messages, provider.MessageInfo{
						ID:       toolPart.Id,
						Role:     role,
						Content:  toolDetails.String(),
						ToolName: toolPart.Tool,
						Agent:    agentName,
					})
				}
			case "step-start":
				// Skip step start markers
				continue
			case "step-finish":
				// Extract token usage from step-finish parts
				if finishPart, err := part.AsStepFinishPart(); err == nil {
					totalTokens += int64(finishPart.Tokens.Input)
					totalTokens += int64(finishPart.Tokens.Output)
					totalTokens += int64(finishPart.Tokens.Reasoning)
					totalTokens += int64(finishPart.Tokens.Cache.Read)
					totalTokens += int64(finishPart.Tokens.Cache.Write)
				}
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

	// Store the calculated context usage
	p.contextUsedMu.Lock()
	p.contextUsed = totalTokens
	p.contextUsedMu.Unlock()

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

	commands := make([]provider.CommandInfo, 0, len(*resp.JSON200))
	for _, cmd := range *resp.JSON200 {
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
		return p.handleMessagePartUpdated(properties)
	case "message.updated":
		// Extract agent from info and store it for when the buffer is created
		// The actual content will come in step-finish event
		if info, ok := properties["info"].(map[string]any); ok {
			if agent, ok := info["agent"].(string); ok {
				p.messageBufferMu.Lock()
				p.pendingAgent = agent
				// Also update existing buffer if it exists
				if p.messageBuffer != nil {
					p.messageBuffer.agent = agent
				}
				p.messageBufferMu.Unlock()
			}
		}
		return provider.AgentEvent{}, nil
	case "message.part.added":
		return provider.AgentEvent{
			Type: provider.EventTypeMessagePart,
			Data: provider.MessagePartData{},
		}, nil
	case "session.diff":
		return p.handleSessionDiff(properties)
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

// handleMessagePartUpdated processes message part events and accumulates content
// until step-finish is received, then returns the complete message
func (p *Provider) handleMessagePartUpdated(properties map[string]any) (provider.AgentEvent, error) {
	part, ok := properties["part"].(map[string]any)
	if !ok {
		// Try to handle legacy format with direct content
		if content, ok := properties["content"].(string); ok {
			return provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{Content: content},
			}, nil
		}
		return provider.AgentEvent{}, nil
	}

	partType, _ := part["type"].(string)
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
			return provider.AgentEvent{
				Type: provider.EventTypeMessageComplete,
				Data: provider.MessagePartData{
					Content: buffer.content.String(),
					Agent:   buffer.agent,
				},
			}, nil
		}
		return provider.AgentEvent{
			Type: provider.EventTypeMessageComplete,
			Data: provider.MessagePartData{},
		}, nil

	default:
		// Handle tool calls or other part types
		if tool, ok := part["tool"].(string); ok {
			// Extract agent from info if available
			var agentName string
			if info, ok := properties["info"].(map[string]any); ok {
				if agent, ok := info["agent"].(string); ok {
					agentName = agent
				}
			}
			return provider.AgentEvent{
				Type: provider.EventTypeMessagePart,
				Data: provider.MessagePartData{
					Tool:  tool,
					Agent: agentName,
				},
			}, nil
		}
	}

	return provider.AgentEvent{}, nil
}

// handleSessionDiff processes session.diff events and extracts file diffs
func (p *Provider) handleSessionDiff(properties map[string]any) (provider.AgentEvent, error) {
	diffData, ok := properties["diff"].([]any)
	if !ok {
		return provider.AgentEvent{}, nil
	}

	files := make([]provider.FileDiff, 0, len(diffData))
	for _, item := range diffData {
		diffItem, ok := item.(map[string]any)
		if !ok {
			continue
		}

		fileDiff := provider.FileDiff{}

		if file, ok := diffItem["file"].(string); ok {
			fileDiff.File = file
		}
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

	return provider.AgentEvent{
		Type: provider.EventTypeDiff,
		Data: provider.DiffData{Files: files},
	}, nil
}
