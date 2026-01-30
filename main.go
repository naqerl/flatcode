package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/ai-shift/flatcode/client"
)

type opencodeEvent struct {
	content string
}

type sessionSelectedMsg struct {
	session *client.Session
}

type clientReadyMsg struct {
	client *client.ClientWithResponses
}

type model struct {
	input     textinput.Model
	width     int
	height    int
	client    *client.ClientWithResponses
	session   *client.Session
	sessionCh chan *client.Session
	clientCh  chan *client.ClientWithResponses
	events    chan opencodeEvent
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func initialModel() model {
	ti := textinput.New()
	ti.Placeholder = "Type message..."
	ti.Focus()
	ti.SetWidth(80)

	ctx, cancel := context.WithCancel(context.Background())

	return model{
		input:     ti,
		width:     80,
		height:    24,
		sessionCh: make(chan *client.Session, 1),
		clientCh:  make(chan *client.ClientWithResponses, 1),
		events:    make(chan opencodeEvent, 100),
		ctx:       ctx,
		cancel:    cancel,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(
		textinput.Blink,
		m.initClient(),
		m.waitForClient(),
		m.waitForSession(),
	)
}

func (m model) waitForClient() tea.Cmd {
	return func() tea.Msg {
		client := <-m.clientCh
		return clientReadyMsg{client: client}
	}
}

func (m model) waitForSession() tea.Cmd {
	return func() tea.Msg {
		session := <-m.sessionCh
		return sessionSelectedMsg{session: session}
	}
}

func (m model) initClient() tea.Cmd {
	return func() tea.Msg {
		c, err := client.NewClientWithResponses("http://127.0.0.1:4096")
		if err != nil {
			return opencodeEvent{content: fmt.Sprintf("[CLI] Error creating client: %v", err)}
		}

		cwd, err := os.Getwd()
		if err != nil {
			return opencodeEvent{content: fmt.Sprintf("[CLI] Error getting cwd: %v", err)}
		}

		m.wg.Add(2)
		go m.listSessions(c, cwd)
		go m.subscribeToEvents(c)

		return opencodeEvent{content: "[CLI] Connecting to OpenCode..."}
	}
}

func (m *model) listSessions(c *client.ClientWithResponses, directory string) {
	defer m.wg.Done()

	resp, err := c.SessionListWithResponse(m.ctx, &client.SessionListParams{
		Directory: &directory,
	})
	if err != nil {
		m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Error listing sessions: %v", err)}
		return
	}

	if resp.JSON200 == nil || len(*resp.JSON200) == 0 {
		m.events <- opencodeEvent{content: "[CLI] No sessions found for this directory"}
		return
	}

	sessions := *resp.JSON200
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Time.Updated > sessions[j].Time.Updated
	})

	m.clientCh <- c
	m.sessionCh <- &sessions[0]
	m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Selected session: %s (%s)", sessions[0].Title, sessions[0].Id)}
}

func (m *model) subscribeToEvents(c *client.ClientWithResponses) {
	defer m.wg.Done()

	time.Sleep(500 * time.Millisecond)

	resp, err := c.EventSubscribe(m.ctx, nil)
	if err != nil {
		m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Error subscribing to events: %v", err)}
		return
	}
	defer resp.Body.Close()

	m.events <- opencodeEvent{content: "[CLI] Connected to event stream"}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		select {
		case <-m.ctx.Done():
			return
		default:
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Error reading events: %v", err)}
				}
				return
			}
			line := scanner.Text()
			if event := m.parseEvent(line); event != nil {
				select {
				case m.events <- opencodeEvent{content: m.formatEvent(event)}:
				case <-m.ctx.Done():
					return
				}
			}
		}
	}
}

func (m *model) parseEvent(line string) map[string]any {
	if !strings.HasPrefix(line, "data: ") {
		return nil
	}

	jsonData := strings.TrimPrefix(line, "data: ")
	if jsonData == "" {
		return nil
	}

	var event map[string]any
	if err := json.Unmarshal([]byte(jsonData), &event); err != nil {
		return nil
	}

	return event
}

func (m *model) formatEvent(event map[string]any) string {
	eventType, _ := event["type"].(string)
	properties, _ := event["properties"].(map[string]any)
	
	switch eventType {
	case "message.part.updated":
		if content, ok := properties["content"].(string); ok {
			return "[LLM] " + content
		}
		// Handle tool calls
		if part, ok := properties["part"].(map[string]any); ok {
			if tool, ok := part["tool"].(string); ok {
				return fmt.Sprintf("[LLM] [Tool: %s]", tool)
			}
		}
	case "message.updated":
		return "[LLM] [Message updated]"
	case "message.part.added":
		return "[LLM] [New message part]"
	case "session.diff":
		return "[SYSTEM] [Session diff updated]"
	case "permission.asked":
		if msg, ok := properties["message"].(string); ok {
			return fmt.Sprintf("[SYSTEM] [Permission] %s", msg)
		}
	case "tool.execute":
		if name, ok := properties["name"].(string); ok {
			return fmt.Sprintf("[SYSTEM] [Tool] %s", name)
		}
	case "agent.cycle":
		return "[SYSTEM] [Agent cycle]"
	case "session.status":
		if status, ok := properties["status"].(map[string]any); ok {
			if statusType, ok := status["type"].(string); ok {
				return fmt.Sprintf("[SYSTEM] [Status: %s]", statusType)
			}
		}
	case "session.updated":
		return "[SYSTEM] [Session updated]"
	case "server.connected":
		return "[SYSTEM] [Server connected]"
	case "server.heartbeat":
		return "" // Skip heartbeat
	case "file.watcher.updated":
		return "" // Skip file watcher events
	}
	
	return fmt.Sprintf("[SYSTEM] [%s]", eventType)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.SetWidth(msg.Width)
		return m, nil

	case opencodeEvent:
		if msg.content == "" {
			return m, nil
		}
		return m, tea.Println(msg.content)

	case clientReadyMsg:
		m.client = msg.client
		return m, nil

	case sessionSelectedMsg:
		m.session = msg.session
		return m, tea.Println("[CLI] Session activated and ready for messages")

	case tea.KeyPressMsg:
		if msg.String() == "enter" {
			content := m.input.Value()
			if content != "" {
				m.input.Reset()
				go m.sendMessage(content)
				return m, tea.Println(fmt.Sprintf("[YOU] %s", content))
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c":
			m.cancel()
			m.wg.Wait()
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

func (m *model) sendMessage(text string) {
	if m.client == nil || m.session == nil {
		m.events <- opencodeEvent{content: "[CLI] Error: Client or session not ready"}
		return
	}

	bodyData := map[string]interface{}{
		"parts": []map[string]interface{}{
			{"text": text, "type": "text"},
		},
	}
	bodyJSON, err := json.Marshal(bodyData)
	if err != nil {
		m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Error marshaling message: %v", err)}
		return
	}

	resp, err := m.client.SessionPromptWithBodyWithResponse(m.ctx, m.session.Id, nil, "application/json", bytes.NewReader(bodyJSON))
	if err != nil {
		m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] Error sending message: %v", err)}
		return
	}

	if resp.HTTPResponse != nil {
		m.events <- opencodeEvent{content: fmt.Sprintf("[CLI] [Sent] Status: %d", resp.HTTPResponse.StatusCode)}
	}
}

func (m model) View() tea.View {
	return tea.NewView(m.input.View())
}

func main() {
	m := initialModel()
	p := tea.NewProgram(m)

	go func() {
		for {
			select {
			case <-m.ctx.Done():
				return
			case evt := <-m.events:
				p.Send(evt)
			}
		}
	}()

	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)
	}
}
