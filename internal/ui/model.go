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
	ctrlXPressed bool // Tracks if Ctrl+X was pressed
}

// NewModel creates a new TUI model
// TODO: Accept context as an argumnthere instead of using backgroun
// TODO: Remove Model suffix from the func's name
func NewModel(p provider.AgentProvider) Model {
	ti := textinput.New()
	ti.Placeholder = "Your prompt..."
	ti.Focus()

	ctx, cancel := context.WithCancel(context.Background())

	return Model{
		input:    ti,
		width:    80,
		height:   24,
		provider: p,
		ctx:      ctx,
		cancel:   cancel,
	}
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
			cmds = append(cmds, tea.Println(fmt.Sprintf("[LLM] %s", msg.Content)))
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
		if msg.String() == "s" {
			return m.showSessionPicker()
		}
		// If it's not 's', just ignore and continue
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

func (m Model) handleSessionListLoaded(msg sessionListLoadedMsg) (tea.Model, tea.Cmd) {
	// TODO: Picker factory should be passed via aggregation
	// to the model
	m.picker = picker.NewBubbleTea("Select Session", m.width, m.height)
	items := make([]picker.Item, len(msg.sessions))
	for i, s := range msg.sessions {
		items[i] = sessionPickerItem{session: s}
	}
	m.picker.SetItems(items)
	m.showPicker = true
	return m, nil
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
		return m, nil
	}

	return m, nil
}

func (m Model) handleMessagePart(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.MessagePartData)
	if !ok {
		return m, nil
	}
	if data.Content != "" {
		return m, tea.Println("[LLM] " + data.Content)
	}
	if data.Tool != "" {
		return m, tea.Println(fmt.Sprintf("[LLM] [Tool: %s]", data.Tool))
	}
	return m, tea.Println("[LLM] [New message part]")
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
