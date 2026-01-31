package ui

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/provider"
	"github.com/ai-shift/flatcode/internal/ui/picker"
)

// sessionPickerItem wraps provider.SessionInfo to implement picker.Item
type sessionPickerItem struct {
	session provider.SessionInfo
}

func (s sessionPickerItem) Title() string       { return s.session.Title }
func (s sessionPickerItem) Description() string { return s.session.Directory }
func (s sessionPickerItem) ID() string          { return s.session.ID }

// agentPickerItem wraps provider.AgentInfo to implement picker.Item
type agentPickerItem struct {
	agent provider.AgentInfo
}

func (a agentPickerItem) Title() string       { return a.agent.Name }
func (a agentPickerItem) Description() string { return a.agent.Description }
func (a agentPickerItem) ID() string          { return a.agent.Name }

// Model represents the TUI application state
type Model struct {
	input        textinput.Model
	width        int
	height       int
	provider     provider.AgentProvider
	ctx          context.Context
	cancel       context.CancelFunc
	picker       picker.Picker
	showPicker   bool
	pickerType   string // "session" or "agent"
	ctrlXPressed bool   // Tracks if Ctrl+X was pressed
	currentAgent string // Current agent name
	defaultAgent string // Default agent name (for placeholder)
}

// NewModel creates a new TUI model
// TODO: Accept context as an argumnthere instead of using backgroun
// TODO: Remove Model suffix from the func's name
func NewModel(p provider.AgentProvider) Model {
	ti := textinput.New()
	ti.Placeholder = "Your prompt..."
	ti.Focus()

	ctx, cancel := context.WithCancel(context.Background())

	m := Model{
		input:        ti,
		width:        80,
		height:       24,
		provider:     p,
		ctx:          ctx,
		cancel:       cancel,
		defaultAgent: "default",
		currentAgent: "default",
	}
	m.updatePromptPrefix()
	return m
}

// updatePromptPrefix updates the prompt prefix based on current agent
func (m *Model) updatePromptPrefix() {
	agentName := m.currentAgent
	if agentName == "" {
		agentName = m.defaultAgent
	}
	m.input.Prompt = fmt.Sprintf("[%s] < ", agentName)
}

// Init initializes the model
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		textinput.Blink,
		m.initProvider(),
	)
}

// TODO: Aggregate provider instead of initing it here
func (m Model) initProvider() tea.Cmd {
	return func() tea.Msg {
		if err := m.provider.Init(m.ctx); err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error initializing provider: %v", err)},
			}
		}
		return provider.AgentEvent{
			Type: provider.EventTypeConnected,
			Data: provider.ConnectedData{Message: "[CLI] Connecting to OpenCode..."},
		}
	}
}

// Update handles messages and updates the model
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle picker mode
	if m.showPicker {
		return m.handlePickerUpdate(msg)
	}

	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.handleWindowSize(msg)

	case provider.AgentEvent:
		return m.handleAgentEvent(msg)

	case sessionListLoadedMsg:
		return m.handleSessionListLoaded(msg)

	case agentListLoadedMsg:
		return m.handleAgentListLoaded(msg)

	case agentsInitializedMsg:
		return m.handleAgentsInitialized(msg)

	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	}

	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handlePickerUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	newPicker, cmd := m.picker.Update(msg)
	m.picker = newPicker.(picker.Picker)

	if m.picker.IsDone() {
		m.showPicker = false
		if result := m.picker.GetResult(); result != nil {
			if m.pickerType == "agent" {
				return m.setAgent(result.ID)
			}
			return m.setSession(result.ID, result.Title)
		}
	}

	return m, cmd
}

func (m Model) setSession(sessionID string, newSessionTitle string) (tea.Model, tea.Cmd) {
	// Get current session title before switching
	var fromTitle string
	if currentSession := m.provider.Session(); currentSession != nil {
		fromTitle = currentSession.Title
	}

	messages, err := m.provider.SetSession(m.ctx, sessionID)
	if err != nil {
		return m, tea.Println(fmt.Sprintf("[ERROR] Failed to set session: %v", err))
	}

	// Print session switch message
	var cmds []tea.Cmd
	if fromTitle != "" {
		cmds = append(cmds, tea.Println(fmt.Sprintf("Session switched [from:%s] [to:%s]", fromTitle, newSessionTitle)))
	} else {
		cmds = append(cmds, tea.Println(fmt.Sprintf("Session switched [to:%s]", newSessionTitle)))
	}

	// Print all messages from history
	for _, msg := range messages {
		if msg.Role == "user" {
			cmds = append(cmds, tea.Println(fmt.Sprintf("[YOU] %s", msg.Content)))
		} else {
			cmds = append(cmds, tea.Println(fmt.Sprintf("[%s] %s", m.getAgentLabel(), msg.Content)))
		}
	}

	return m, tea.Batch(cmds...)
}

func (m Model) handleWindowSize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height
	m.input.SetWidth(msg.Width)
	return m, nil
}

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Handle Ctrl+X prefix
	if msg.String() == "ctrl+x" {
		m.ctrlXPressed = true
		return m, nil
	}

	// If Ctrl+X was pressed, check for the next key
	if m.ctrlXPressed {
		m.ctrlXPressed = false // Reset the prefix
		switch msg.String() {
		case "s":
			return m.showSessionPicker()
		case "a":
			return m.showAgentPicker()
		}
		// If it's not 's' or 'a', just ignore and continue
	}

	if msg.String() == "enter" {
		return m.handleEnter()
	}

	switch msg.String() {
	case "ctrl+c":
		m.cancel()
		m.provider.Close()
		return m, tea.Quit
	default:
		if !m.input.Focused() {
			return m, m.input.Focus()
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) showSessionPicker() (tea.Model, tea.Cmd) {
	// Load sessions asynchronously
	return m, func() tea.Msg {
		sessions, err := m.provider.ListSessions(m.ctx)
		if err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error loading sessions: %v", err)},
			}
		}

		return sessionListLoadedMsg{sessions: sessions}
	}
}

// sessionListLoadedMsg is sent when sessions are loaded
type sessionListLoadedMsg struct {
	sessions []provider.SessionInfo
}

// agentListLoadedMsg is sent when agents are loaded
type agentListLoadedMsg struct {
	agents []provider.AgentInfo
}

// agentsInitializedMsg is sent when agents are loaded on startup
type agentsInitializedMsg struct {
	agents []provider.AgentInfo
}

func (m Model) handleEnter() (tea.Model, tea.Cmd) {
	content := m.input.Value()
	if content == "" {
		return m, nil
	}

	m.input.Reset()

	// Send message (now async in provider)
	if err := m.provider.SendMessage(m.ctx, content); err != nil {
		return m, tea.Println(fmt.Sprintf("[ERROR] %v", err))
	}

	return m, tea.Println(fmt.Sprintf("[YOU] %s", content))
}

func (m Model) loadAgents() tea.Cmd {
	return func() tea.Msg {
		agents, err := m.provider.ListAgents(m.ctx)
		if err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error loading agents: %v", err)},
			}
		}

		return agentsInitializedMsg{agents: agents}
	}
}

func (m Model) handleSessionListLoaded(msg sessionListLoadedMsg) (tea.Model, tea.Cmd) {
	// TODO: Picker factory should be passed via aggregation
	// to the model
	m.picker = picker.NewBubbleTea("Select Session", m.width, m.height)
	items := make([]picker.Item, len(msg.sessions))
	for i, s := range msg.sessions {
		items[i] = sessionPickerItem{session: s}
	}
	m.picker.SetItems(items)
	m.pickerType = "session"
	m.showPicker = true
	return m, nil
}

func (m Model) showAgentPicker() (tea.Model, tea.Cmd) {
	// Load agents asynchronously
	return m, func() tea.Msg {
		agents, err := m.provider.ListAgents(m.ctx)
		if err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error loading agents: %v", err)},
			}
		}

		return agentListLoadedMsg{agents: agents}
	}
}

func (m Model) handleAgentListLoaded(msg agentListLoadedMsg) (tea.Model, tea.Cmd) {
	m.picker = picker.NewBubbleTea("Select Agent", m.width, m.height)
	items := make([]picker.Item, len(msg.agents))
	for i, a := range msg.agents {
		items[i] = agentPickerItem{agent: a}
	}
	m.picker.SetItems(items)
	m.pickerType = "agent"
	m.showPicker = true
	return m, nil
}

func (m Model) setAgent(agentName string) (tea.Model, tea.Cmd) {
	if err := m.provider.SetAgent(m.ctx, agentName); err != nil {
		return m, tea.Println(fmt.Sprintf("[ERROR] Failed to set agent: %v", err))
	}

	m.currentAgent = agentName
	m.updatePromptPrefix()

	return m, tea.Println(fmt.Sprintf("Agent switched [to:%s]", agentName))
}

func (m Model) handleAgentsInitialized(msg agentsInitializedMsg) (tea.Model, tea.Cmd) {
	if len(msg.agents) > 0 {
		// Use the first agent
		firstAgent := msg.agents[0]
		if err := m.provider.SetAgent(m.ctx, firstAgent.Name); err != nil {
			return m, tea.Println(fmt.Sprintf("[ERROR] Failed to set initial agent: %v", err))
		}
		m.currentAgent = firstAgent.Name
		m.updatePromptPrefix()
	}
	return m, nil
}

// getAgentLabel returns the formatted agent label for display
func (m Model) getAgentLabel() string {
	if m.currentAgent != "" {
		return m.currentAgent
	}
	return m.defaultAgent
}

func (m Model) handleAgentEvent(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	switch evt.Type {
	case provider.EventTypeMessagePart:
		return m.handleMessagePart(evt)

	case provider.EventTypeToolCall:
		return m.handleToolCall(evt)

	case provider.EventTypePermissionRequest:
		return m.handlePermissionRequest(evt)

	case provider.EventTypeStatus:
		return m.handleStatus(evt)

	case provider.EventTypeError:
		return m.handleError(evt)

	case provider.EventTypeMessageComplete:
		return m, nil

	case provider.EventTypeDiff:
		return m, nil

	case provider.EventTypeSessionUpdated:
		return m, nil

	case provider.EventTypeConnected:
		// Provider is now initialized, load agents
		return m, m.loadAgents()
	}

	return m, nil
}

func (m Model) handleMessagePart(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.MessagePartData)
	if !ok {
		return m, nil
	}
	agentLabel := m.getAgentLabel()
	if data.Content != "" {
		return m, tea.Println(fmt.Sprintf("[%s] %s", agentLabel, data.Content))
	}
	if data.Tool != "" {
		return m, tea.Println(fmt.Sprintf("[%s] [Tool: %s]", agentLabel, data.Tool))
	}
	return m, tea.Println(fmt.Sprintf("[%s] [New message part]", agentLabel))
}

func (m Model) handleToolCall(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.ToolCallData)
	if !ok {
		return m, nil
	}
	return m, tea.Println(fmt.Sprintf("[SYSTEM] [Tool] %s", data.Name))
}

func (m Model) handlePermissionRequest(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.PermissionRequestData)
	if !ok {
		return m, nil
	}
	return m, tea.Println(fmt.Sprintf("[SYSTEM] [Permission] %s", data.Message))
}

func (m Model) handleStatus(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.StatusData)
	if !ok {
		return m, nil
	}
	return m, tea.Println(fmt.Sprintf("[SYSTEM] [Status: %s]", data.Status))
}

func (m Model) handleError(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.ErrorData)
	if !ok {
		return m, tea.Println("[CLI] Error")
	}
	return m, tea.Println("[CLI] " + data.Error)
}

// View renders the UI
func (m Model) View() tea.View {
	if m.showPicker {
		return m.picker.View()
	}
	return tea.NewView(m.input.View())
}
