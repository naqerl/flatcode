package main

import (
	"context"
	"fmt"
	"os"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/internal/provider"
	"github.com/ai-shift/flatcode/internal/provider/opencode"
)

type model struct {
	input    textinput.Model
	width    int
	height   int
	provider provider.AgentProvider
	ctx      context.Context
	cancel   context.CancelFunc
}

func initialModel(p provider.AgentProvider) model {
	ti := textinput.New()
	ti.Placeholder = "Type message..."
	ti.Focus()
	ti.SetWidth(80)

	ctx, cancel := context.WithCancel(context.Background())

	return model{
		input:    ti,
		width:    80,
		height:   24,
		provider: p,
		ctx:      ctx,
		cancel:   cancel,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(
		textinput.Blink,
		m.initProvider(),
	)
}

func (m model) initProvider() tea.Cmd {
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

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.SetWidth(msg.Width)
		return m, nil

	case provider.AgentEvent:
		return m.handleAgentEvent(msg)

	case tea.KeyPressMsg:
		if msg.String() == "enter" {
			content := m.input.Value()
			if content != "" {
				m.input.Reset()
				go func() {
					if err := m.provider.SendMessage(m.ctx, content); err != nil {
						// Error will come through events channel
					}
				}()
				return m, tea.Println(fmt.Sprintf("[YOU] %s", content))
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c":
			m.cancel()
			m.provider.Close()
			return m, tea.Quit
		default:
			if !m.input.Focused() {
				cmd = m.input.Focus()
			}
		}
	}

	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) handleAgentEvent(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	switch evt.Type {
	case provider.EventTypeMessagePart:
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

	case provider.EventTypeMessageComplete:
		return m, tea.Println("[LLM] [Message updated]")

	case provider.EventTypeToolCall:
		data, ok := evt.Data.(provider.ToolCallData)
		if !ok {
			return m, nil
		}
		return m, tea.Println(fmt.Sprintf("[SYSTEM] [Tool] %s", data.Name))

	case provider.EventTypePermissionRequest:
		data, ok := evt.Data.(provider.PermissionRequestData)
		if !ok {
			return m, nil
		}
		return m, tea.Println(fmt.Sprintf("[SYSTEM] [Permission] %s", data.Message))

	case provider.EventTypeDiff:
		return m, tea.Println("[SYSTEM] [Session diff updated]")

	case provider.EventTypeStatus:
		data, ok := evt.Data.(provider.StatusData)
		if !ok {
			return m, nil
		}
		return m, tea.Println(fmt.Sprintf("[SYSTEM] [Status: %s]", data.Status))

	case provider.EventTypeSessionUpdated:
		return m, tea.Println("[SYSTEM] [Session updated]")

	case provider.EventTypeConnected:
		data, ok := evt.Data.(provider.ConnectedData)
		if !ok {
			return m, tea.Println("[CLI] Connected")
		}
		return m, tea.Println("[CLI] " + data.Message)

	case provider.EventTypeError:
		data, ok := evt.Data.(provider.ErrorData)
		if !ok {
			return m, tea.Println("[CLI] Error")
		}
		return m, tea.Println("[CLI] " + data.Error)
	}

	return m, nil
}

func (m model) View() tea.View {
	return tea.NewView(m.input.View())
}

func main() {
	prov := opencode.NewProvider("http://127.0.0.1:4096")
	m := initialModel(prov)
	p := tea.NewProgram(m)

	go func() {
		for {
			select {
			case <-m.ctx.Done():
				return
			case evt := <-prov.Events():
				p.Send(evt)
			}
		}
	}()

	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)
	}
}
