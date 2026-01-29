package main

import (
	"fmt"
	"os"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func main() {
	m := initialModel()
	p := tea.NewProgram(m)

	// Start goroutine that sends messages in a loop
	go func() {
		for {
			time.Sleep(2 * time.Second)
			p.Send(flatcodeMessage{content: "Test log"})
		}
	}()

	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)
	}
}

type flatcodeMessage struct {
	content string
}

type model struct {
	textarea textarea.Model
}

func initialModel() model {
	t := textarea.New()
	t.Placeholder = "Type something..."
	t.ShowLineNumbers = false
	t.SetHeight(1)
	t.Focus()

	// Remove cursor line background
	focusedStyle, blurredStyle := textarea.DefaultStyles()
	focusedStyle.CursorLine = lipgloss.NewStyle()
	blurredStyle.CursorLine = lipgloss.NewStyle()
	t.FocusedStyle = focusedStyle
	t.BlurredStyle = blurredStyle

	return model{textarea: t}
}

func (m model) Init() tea.Cmd {
	return textarea.Blink
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case flatcodeMessage:
		return m, tea.Println(msg.content)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "enter":
			content := m.textarea.Value()
			m.textarea.Reset()
			return m, tea.Println(content)
		}
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m, cmd
}

func (m model) View() string {
	return m.textarea.View()
}
