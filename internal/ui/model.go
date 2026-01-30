package ui

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/provider"
)

// Model represents the TUI application state
type Model struct {
	input    textinput.Model
	width    int
	height   int
	provider provider.AgentProvider
	ctx      context.Context
	cancel   context.CancelFunc
}

// NewModel creates a new TUI model
func NewModel(p provider.AgentProvider) Model {
	ti := textinput.New()
	ti.Placeholder = "Type message..."
	ti.Focus()
	ti.SetWidth(80)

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
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.handleWindowSize(msg)

	case provider.AgentEvent:
		return m.handleAgentEvent(msg)

	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	}

	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handleWindowSize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height
	m.input.SetWidth(msg.Width)
	return m, nil
}

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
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

func (m Model) handleAgentEvent(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	switch evt.Type {
	case provider.EventTypeMessagePart:
		return m.handleMessagePart(evt)

	case provider.EventTypeMessageComplete:
		return m, tea.Println("[LLM] [Message updated]")

	case provider.EventTypeToolCall:
		return m.handleToolCall(evt)

	case provider.EventTypePermissionRequest:
		return m.handlePermissionRequest(evt)

	case provider.EventTypeDiff:
		return m, tea.Println("[SYSTEM] [Session diff updated]")

	case provider.EventTypeStatus:
		return m.handleStatus(evt)

	case provider.EventTypeSessionUpdated:
		return m, tea.Println("[SYSTEM] [Session updated]")

	case provider.EventTypeConnected:
		return m.handleConnected(evt)

	case provider.EventTypeError:
		return m.handleError(evt)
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

func (m Model) handleConnected(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.ConnectedData)
	if !ok {
		return m, tea.Println("[CLI] Connected")
	}
	return m, tea.Println("[CLI] " + data.Message)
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
	return tea.NewView(m.input.View())
}

// Context returns the model's context
func (m Model) Context() context.Context {
	return m.ctx
}

// Cancel cancels the model's context
func (m Model) Cancel() {
	m.cancel()
}
