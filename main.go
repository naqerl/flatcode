package main

import (
	"fmt"
	"os"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type flatcodeMessage struct {
	content string
}

type model struct {
	input  textinput.Model
	width  int
	height int
}

func initialModel() model {
	ti := textinput.New()
	ti.Placeholder = "Type something..."
	ti.Focus()
	ti.SetWidth(80)

	return model{input: ti, width: 80, height: 24}
}

func (m model) Init() tea.Cmd {
	return textinput.Blink
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.SetWidth(msg.Width)
		return m, nil

	case flatcodeMessage:
		return m, tea.Println(msg.content)

	case tea.KeyPressMsg:
		if msg.String() == "enter" {
			content := m.input.Value()
			if content != "" {
				m.input.Reset()
				return m, tea.Println(content)
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c":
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

func (m model) View() tea.View {
	return tea.NewView(m.input.View())
}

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
