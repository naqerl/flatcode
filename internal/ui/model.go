package ui

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/ai-shift/flatcode/internal/provider"
	"github.com/ai-shift/flatcode/internal/ui/diff"
	"github.com/ai-shift/flatcode/internal/ui/markdown"
	"github.com/ai-shift/flatcode/internal/ui/picker"
	"github.com/ai-shift/flatcode/internal/ui/theme"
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

// modelPickerItem wraps provider.ModelInfo to implement picker.Item
type modelPickerItem struct {
	model provider.ModelInfo
}

func (m modelPickerItem) Title() string       { return m.model.Name }
func (m modelPickerItem) Description() string { return m.model.ProviderName }
func (m modelPickerItem) ID() string {
	return fmt.Sprintf("%s/%s", m.model.ProviderID, m.model.ModelID)
}

// commandPickerItem wraps provider.CommandInfo to implement picker.Item
type commandPickerItem struct {
	command provider.CommandInfo
}

func (c commandPickerItem) Title() string       { return c.command.Name }
func (c commandPickerItem) Description() string { return c.command.Description }
func (c commandPickerItem) ID() string          { return c.command.Name }

// Model represents the TUI application state
type Model struct {
	input            textinput.Model
	width            int
	height           int
	provider         provider.AgentProvider
	ctx              context.Context
	cancel           context.CancelFunc
	picker           picker.Picker
	showPicker       bool
	pickerType       string                 // "session", "agent", "model", or "command"
	ctrlXPressed     bool                   // Tracks if Ctrl+X was pressed
	currentAgent     string                 // Current agent name
	defaultAgent     string                 // Default agent name (for placeholder)
	currentModel     *provider.ModelInfo    // Current model info
	spinner          spinner.Model          // Spinner for loading animation
	isProcessing     bool                   // Track if waiting for response
	markdownRenderer *markdown.Renderer     // Markdown renderer for LLM responses
	diffRenderer     diff.Renderer          // Diff renderer for patches and diffs
	commands         []provider.CommandInfo // Available slash commands from opencode
}

// NewModel creates a new TUI model
// TODO: Accept context as an argumnthere instead of using backgroun
// TODO: Remove Model suffix from the func's name
func NewModel(p provider.AgentProvider) Model {
	ti := textinput.New()
	ti.Placeholder = "Your prompt..."
	ti.Prompt = "> "
	ti.Focus()

	ctx, cancel := context.WithCancel(context.Background())

	// Initialize spinner
	sp := spinner.New()
	sp.Spinner = spinner.Dot

	// Initialize markdown renderer
	renderer, err := markdown.NewRenderer()
	if err != nil {
		slog.Error("failed to create markdown renderer", "error", err)
	}

	// Initialize diff renderer
	diffRenderer := diff.New()

	m := Model{
		input:            ti,
		width:            80,
		height:           24,
		provider:         p,
		ctx:              ctx,
		cancel:           cancel,
		defaultAgent:     "default",
		currentAgent:     "default",
		spinner:          sp,
		isProcessing:     false,
		markdownRenderer: renderer,
		diffRenderer:     diffRenderer,
	}
	return m
}

// Init initializes the model
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		textinput.Blink,
		m.initProvider(),
		m.spinner.Tick,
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

	case modelListLoadedMsg:
		return m.handleModelListLoaded(msg)

	case commandListLoadedMsg:
		return m.handleCommandListLoaded(msg)

	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		// Continue ticking if still processing
		if m.isProcessing {
			return m, cmd
		}
		return m, nil
	}

	m.input, cmd = m.input.Update(msg)
	// Continue spinner tick if processing
	if m.isProcessing {
		return m, tea.Batch(cmd, m.spinner.Tick)
	}
	return m, cmd
}

func (m Model) handlePickerUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	newPicker, cmd := m.picker.Update(msg)
	m.picker = newPicker.(picker.Picker)

	if m.picker.IsDone() {
		m.showPicker = false
		if result := m.picker.GetResult(); result != nil {
			switch m.pickerType {
			case "agent":
				return m.setAgent(result.ID)
			case "model":
				return m.setModel(result.ID)
			case "command":
				return m.executeCommand(result.ID)
			default:
				return m.setSession(result.ID, result.Title)
			}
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

	// Print all messages from history with colored headers only
	for _, msg := range messages {
		// Log when printing message with empty content
		if msg.Content == "" {
			slog.Error("printing message with empty content",
				"msg_id", msg.ID,
				"role", msg.Role,
			)
		}

		_, cmd := m.renderMessage(msg.Role, msg.Content, msg.ToolName, msg.Agent)
		cmds = append(cmds, cmd)

		// Render any diffs associated with this message
		for _, diffData := range msg.Diffs {
			for _, fileDiff := range diffData.Files {
				renderedDiff, err := m.diffRenderer.RenderDiff(fileDiff.Before, fileDiff.After, fileDiff.File)
				if err != nil {
					slog.Error("failed to render diff from history", "error", err, "file", fileDiff.File)
					continue
				}

				// Use agent from message or default to "build"
				author := msg.Agent
				if author == "" {
					author = "build"
				}
				patchInfo := fmt.Sprintf("patch %s +%d/-%d", fileDiff.File, fileDiff.Additions, fileDiff.Deletions)
				fullContent := fmt.Sprintf("%s\n%s", patchInfo, renderedDiff)
				cmds = append(cmds, m.PrintMessage(author, fullContent))
			}
		}
	}

	// Force a view refresh to ensure prompt and status bar are visible
	// after printing all the session history messages
	cmds = append(cmds, func() tea.Msg {
		return tea.WindowSizeMsg{Width: m.width, Height: m.height}
	})

	// Ensure input field is focused so cursor is visible
	m.input.Focus()

	return m, tea.Sequence(cmds...)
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
		case "m":
			return m.showModelPicker()
		case "c":
			return m.showCommandPicker()
		}
		// If it's not 's', 'a', 'm', or 'c', just ignore and continue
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

// modelListLoadedMsg is sent when models are loaded
type modelListLoadedMsg struct {
	models []provider.ModelInfo
}

// commandListLoadedMsg is sent when commands are loaded
type commandListLoadedMsg struct {
	commands []provider.CommandInfo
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

	// Set processing state to show spinner
	m.isProcessing = true

	return m, tea.Batch(
		m.PrintMessage("YOU", content),
		m.spinner.Tick,
	)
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
	m.picker = picker.New("Select Session", m.width, m.height)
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
	m.picker = picker.New("Select Agent", m.width, m.height)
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
	// Clear current model when switching agents (model is per-agent)
	m.currentModel = nil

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
		// Initialize model from agent info if available
		if firstAgent.ProviderID != "" && firstAgent.ModelID != "" {
			m.currentModel = &provider.ModelInfo{
				ProviderID: firstAgent.ProviderID,
				ModelID:    firstAgent.ModelID,
			}
		}
	}
	return m, nil
}

func (m Model) showModelPicker() (tea.Model, tea.Cmd) {
	// Load models asynchronously
	return m, func() tea.Msg {
		models, err := m.provider.ListModels(m.ctx)
		if err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error loading models: %v", err)},
			}
		}

		return modelListLoadedMsg{models: models}
	}
}

func (m Model) showCommandPicker() (tea.Model, tea.Cmd) {
	// Load commands asynchronously from opencode
	return m, func() tea.Msg {
		commands, err := m.provider.ListCommands(m.ctx)
		if err != nil {
			return provider.AgentEvent{
				Type: provider.EventTypeError,
				Data: provider.ErrorData{Error: fmt.Sprintf("[CLI] Error loading commands: %v", err)},
			}
		}

		return commandListLoadedMsg{commands: commands}
	}
}

func (m Model) handleCommandListLoaded(msg commandListLoadedMsg) (tea.Model, tea.Cmd) {
	if len(msg.commands) == 0 {
		return m, tea.Println("[INFO] No commands available.")
	}

	// Store commands in model
	m.commands = msg.commands

	m.picker = picker.New("Select Command", m.width, m.height)
	items := make([]picker.Item, len(msg.commands))
	for i, cmd := range msg.commands {
		items[i] = commandPickerItem{command: cmd}
	}
	m.picker.SetItems(items)
	m.pickerType = "command"
	m.showPicker = true
	return m, nil
}

func (m Model) executeCommand(commandName string) (tea.Model, tea.Cmd) {
	// Execute the slash command - events will be sent by the provider
	m.provider.ExecuteCommand(m.ctx, commandName, nil)
	return m, nil
}

func (m Model) handleModelListLoaded(msg modelListLoadedMsg) (tea.Model, tea.Cmd) {
	m.picker = picker.New("Select Model", m.width, m.height)
	items := make([]picker.Item, len(msg.models))
	for i, model := range msg.models {
		items[i] = modelPickerItem{model: model}
	}
	m.picker.SetItems(items)
	m.pickerType = "model"
	m.showPicker = true
	return m, nil
}

func (m Model) setModel(modelSlug string) (tea.Model, tea.Cmd) {
	// Parse provider/model from slug
	parts := strings.Split(modelSlug, "/")
	if len(parts) != 2 {
		return m, tea.Println(fmt.Sprintf("[ERROR] Invalid model slug: %s", modelSlug))
	}
	providerID, modelID := parts[0], parts[1]

	if err := m.provider.SetModel(m.ctx, providerID, modelID); err != nil {
		return m, tea.Println(fmt.Sprintf("[ERROR] Failed to set model: %v", err))
	}

	// Update current model in UI
	m.currentModel = &provider.ModelInfo{
		ProviderID: providerID,
		ModelID:    modelID,
	}

	return m, tea.Println(fmt.Sprintf("Model switched [to:%s]", modelSlug))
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
		return m, nil

	case provider.EventTypePermissionRequest:
		return m, nil

	case provider.EventTypeToolCall:
		return m, nil

	case provider.EventTypeStatus:
		return m.handleStatusEvent(evt)

	case provider.EventTypeError:
		return m, nil

	case provider.EventTypeMessageComplete:
		return m.handleMessageComplete(evt)

	case provider.EventTypeDiff:
		return m.handleDiffEvent(evt)

	case provider.EventTypeSessionUpdated:
		return m, nil

	case provider.EventTypeConnected:
		// Provider is now initialized, load agents
		return m, m.loadAgents()

	case provider.EventTypeCommandStart:
		return m.handleCommandStart(evt)

	case provider.EventTypeCommandComplete:
		return m.handleCommandComplete(evt)
	}

	return m, nil
}

func (m Model) handleMessageComplete(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.MessagePartData)
	if !ok {
		return m, nil
	}

	if data.Content != "" {
		_, cmd := m.renderMessage("assistant", data.Content, "", data.Agent)
		return m, cmd
	}

	if data.Tool != "" {
		_, cmd := m.renderMessage("assistant", "", data.Tool, data.Agent)
		return m, cmd
	}

	return m, nil
}

func (m Model) handleDiffEvent(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.DiffData)
	if !ok {
		return m, nil
	}

	var cmds []tea.Cmd

	for _, fileDiff := range data.Files {
		// Render the diff using delta
		renderedDiff, err := m.diffRenderer.RenderDiff(fileDiff.Before, fileDiff.After, fileDiff.File)
		if err != nil {
			slog.Error("failed to render diff", "error", err, "file", fileDiff.File)
			// Fallback to simple representation
			renderedDiff = fmt.Sprintf("--- %s\n+++ %s\n", fileDiff.File, fileDiff.File)
		}

		// Use current agent or default to "build"
		author := m.getAgentLabel()
		if author == "" {
			author = "build"
		}
		patchInfo := fmt.Sprintf("patch %s +%d/-%d", fileDiff.File, fileDiff.Additions, fileDiff.Deletions)
		fullContent := fmt.Sprintf("%s\n%s", patchInfo, renderedDiff)
		cmds = append(cmds, m.PrintMessage(author, fullContent))
	}

	return m, tea.Batch(cmds...)
}

func (m Model) handleCommandStart(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.CommandStartData)
	if !ok {
		return m, nil
	}

	return m, m.PrintMessage("command", fmt.Sprintf("/%s", data.Command))
}

func (m Model) handleCommandComplete(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.CommandCompleteData)
	if !ok {
		return m, nil
	}

	if data.Error != "" {
		return m, tea.Println(fmt.Sprintf("[ERROR] Command /%s failed: %s", data.Command, data.Error))
	}

	return m, tea.Println(fmt.Sprintf("[CLI] Command /%s executed successfully", data.Command))
}

// PrintMessage prints a message with an author header using consistent coloring
// Format: [<author>] <content>
func (m Model) PrintMessage(author string, content string) tea.Cmd {
	headerColor := theme.ToColor(author)
	headerStyle := lipgloss.NewStyle().Foreground(headerColor).Bold(true)
	header := headerStyle.Render(fmt.Sprintf("[%s]", author))
	return tea.Println(fmt.Sprintf("%s %s", header, content))
}

// renderMessage renders a single message with appropriate header and formatting
func (m Model) renderMessage(role string, content string, toolName string, agent string) (string, tea.Cmd) {
	switch role {
	case "user":
		renderedContent := m.renderMarkdown(content)
		cmd := m.PrintMessage("YOU", renderedContent)
		return fmt.Sprintf("[YOU] %s", content), cmd
	case "assistant":
		// Use provided agent or fall back to current agent
		author := agent
		if author == "" {
			author = m.getAgentLabel()
		}

		if toolName != "" {
			// Tool name goes in content, not author
			toolContent := fmt.Sprintf("tool:%s %s", toolName, content)
			cmd := m.PrintMessage(author, toolContent)
			return fmt.Sprintf("[%s] %s", author, toolContent), cmd
		}

		renderedContent := m.renderMarkdown(content)
		cmd := m.PrintMessage(author, renderedContent)
		return fmt.Sprintf("[%s] %s", author, content), cmd
	default:
		return content, tea.Println(content)
	}
}

func (m Model) handleStatusEvent(evt provider.AgentEvent) (tea.Model, tea.Cmd) {
	data, ok := evt.Data.(provider.StatusData)
	if !ok {
		return m, nil
	}

	switch data.Status {
	case "busy":
		m.isProcessing = true
		return m, m.spinner.Tick
	case "idle":
		m.isProcessing = false
	}

	return m, nil
}

// View renders the UI
func (m Model) View() tea.View {
	if m.showPicker {
		return m.picker.View()
	}

	// Build the view with input and status line
	var view strings.Builder
	view.WriteString(m.input.View())
	view.WriteString("\n")
	view.WriteString(m.renderStatusLine())

	return tea.NewView(view.String())
}

// renderStatusLine renders the status line at the bottom, taking full terminal width
func (m Model) renderStatusLine() string {
	// Left side: agent and model info
	agentName := m.currentAgent
	if agentName == "" {
		agentName = m.defaultAgent
	}

	// Build left parts - each with status background
	var leftParts []string
	// Agent with consistent color from ToColor + status background
	agentColor := theme.ToColor(agentName)
	agentStyle := lipgloss.NewStyle().Foreground(agentColor).Background(theme.Colors.StatusBackground).Bold(true)
	agentPart := agentStyle.Render(fmt.Sprintf("[%s]", agentName))
	leftParts = append(leftParts, agentPart)

	if m.currentModel != nil {
		// Model with default status foreground + status background
		modelPart := theme.Styles.StatusLine.Render(fmt.Sprintf("model:%s", m.currentModel.ModelID))
		leftParts = append(leftParts, modelPart)
	}

	if m.isProcessing {
		// Spinner with status background
		spinnerPart := theme.Styles.StatusLine.Render(m.spinner.View())
		leftParts = append(leftParts, spinnerPart)
	}

	// Join left parts with styled separators
	separatorStyle := lipgloss.NewStyle().Background(theme.Colors.StatusBackground)
	styledSeparator := separatorStyle.Render(" | ")
	leftText := strings.Join(leftParts, styledSeparator)

	// Right side: context usage
	currentSession := m.provider.Session()
	var rightParts []string
	if currentSession != nil && currentSession.ContextLimit > 0 {
		percentage := float64(currentSession.ContextUsed) / float64(currentSession.ContextLimit) * 100
		ctxPart := theme.Styles.StatusLine.Render(fmt.Sprintf("ctx:%.0f%%", percentage))
		rightParts = append(rightParts, ctxPart)
	} else {
		ctxPart := theme.Styles.StatusLine.Render("ctx:--%")
		rightParts = append(rightParts, ctxPart)
	}

	// Session title (if there's room)
	var titlePart string
	if currentSession != nil && currentSession.Title != "" {
		title := currentSession.Title
		separator := " | "
		leftWidth := lipgloss.Width(leftText)
		rightWidth := lipgloss.Width(strings.Join(rightParts, styledSeparator))
		separatorWidth := lipgloss.Width(separator)
		minWidth := leftWidth + rightWidth + separatorWidth
		if m.width > minWidth+len(title)+3 {
			titlePart = styledSeparator + theme.Styles.StatusLine.Render(title)
		}
	}

	// Build status line
	statusText := leftText + titlePart

	// Calculate padding
	statusWidth := lipgloss.Width(statusText)
	rightText := strings.Join(rightParts, styledSeparator)
	rightWidth := lipgloss.Width(rightText)
	remainingWidth := m.width - statusWidth - rightWidth

	if remainingWidth > 0 {
		// Add spaces with status background, then right parts
		padding := theme.Styles.StatusLine.Render(strings.Repeat(" ", remainingWidth))
		statusText += padding + rightText
	} else {
		statusText += " " + rightText
	}

	return statusText
}

// renderMarkdown renders markdown content to styled terminal output
func (m Model) renderMarkdown(content string) string {
	rendered, err := m.markdownRenderer.Render(content)
	if err != nil {
		slog.Error("failed to render markdown", "error", err)
		return content
	}
	// Only trim leading whitespace, preserve internal formatting
	return strings.TrimLeft(rendered, " \n\r\t")
}
