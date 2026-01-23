package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const gap = "\n\n"

type model struct {
	viewport      viewport.Model
	messages      []string
	textarea      textarea.Model
	senderStyle   lipgloss.Style
	err           error
	hidePrompt    bool
	pendingEvents []map[string]any
}

type (
	errMsg          error
	ServerEventMsg  struct{ Event map[string]any }
	ProgramReadyMsg struct{}
)

func NewModel(chan map[string]any) tea.Model {
	ta := textarea.New()
	ta.Placeholder = "Send a message..."
	ta.Focus()

	ta.Prompt = "┃ "
	ta.CharLimit = 280

	ta.SetWidth(30)
	ta.SetHeight(3)

	// Remove cursor line styling
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()

	ta.ShowLineNumbers = false

	vp := viewport.New(30, 5)
	vp.SetContent(`Welcome to the chat room!
Type a message and press Enter to send.`)

	ta.KeyMap.InsertNewline.SetEnabled(false)

	return model{
		textarea:    ta,
		messages:    []string{},
		viewport:    vp,
		senderStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("5")),
		err:         nil,
	}
}

func (m model) Init() tea.Cmd {
	return func() tea.Msg { return ProgramReadyMsg{} }
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		tiCmd tea.Cmd
		vpCmd tea.Cmd
	)

	m.textarea, tiCmd = m.textarea.Update(msg)
	m.viewport, vpCmd = m.viewport.Update(msg)

	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			fmt.Println(m.textarea.Value())
			return m, tea.Quit
		case tea.KeyEnter:
			m.messages = append(m.messages, m.senderStyle.Render("You: ")+m.textarea.Value())
			m.textarea.Reset()
			m.refreshContent(m.viewport.Height)
		}

	case ServerEventMsg:
		eventStr := fmt.Sprintf("Event: %v", msg.Event)
		m.pendingEvents = append(m.pendingEvents, msg.Event)
		m.messages = append(m.messages, eventStr)
		m.refreshContent(m.viewport.Height)
		return m, nil

	// We handle errors just like any other message
	case errMsg:
		m.err = msg
		return m, nil
	}

	return m, tea.Batch(tiCmd, vpCmd)
}

func (m *model) refreshContent(windowHeight int) {
	content := strings.Join(m.messages, "\n")
	maxViewportHeight := windowHeight - m.textarea.Height() - lipgloss.Height("\n")

	rendered := lipgloss.NewStyle().Width(m.viewport.Width).Render(content)
	lines := strings.Split(rendered, "\n")
	contentHeight := len(lines)

	if contentHeight < maxViewportHeight {
		m.viewport.Height = contentHeight
	} else {
		m.viewport.Height = maxViewportHeight
	}

	if len(m.messages) > 0 {
		m.viewport.SetContent(rendered)
	}
}

func (m model) View() string {
	var promptView string
	if !m.hidePrompt {
		promptView = m.textarea.View()
	}
	return fmt.Sprintf(
		"%s%s%s",
		m.viewport.View(),
		gap,
		promptView,
	)
}
