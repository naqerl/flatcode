package picker

import (
	"fmt"
	"log/slog"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// listItem implements the list.Item interface and wraps our Item
type listItem struct {
	title       string
	description string
	id          string
	index       int
}

func (i listItem) Title() string       { return fmt.Sprintf("(%d) %s", i.index, i.title) }
func (i listItem) Description() string { return i.description }
func (i listItem) ID() string          { return i.id }
func (i listItem) FilterValue() string { return i.title }

// listPicker implements the Picker interface using bubbles/list
type listPicker struct {
	list   list.Model
	result *Result
	done   bool
}

// newListPicker is the private constructor for listPicker
func newListPicker(title string, width, height int) Picker {
	slog.Info("new bubble tea list picker", "title", title, "width", width, "height", height)
	delegate := list.NewDefaultDelegate()
	l := list.New([]list.Item{}, delegate, width, height)

	// Configure custom keymap for tmux-like behavior
	l.KeyMap = list.KeyMap{
		CursorUp:             key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		CursorDown:           key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Filter:               key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		ClearFilter:          key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "clear")),
		CancelWhileFiltering: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		AcceptWhileFiltering: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "apply")),
		Quit:                 key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc/q", "quit")),
		ForceQuit:            key.NewBinding(key.WithKeys("ctrl+c")),
	}

	picker := &listPicker{
		list: l,
	}

	picker.list.SetDelegate(delegate)

	return picker
}

// init function assigns the private constructor to the public New variable
func init() {
	New = newListPicker
}

func (p *listPicker) SetItems(items []Item) {
	listItems := make([]list.Item, len(items))
	for i, item := range items {
		listItems[i] = listItem{
			title:       item.Title(),
			description: item.Description(),
			id:          item.ID(),
			index:       i,
		}
	}
	p.list.SetItems(listItems)
}

func (p *listPicker) GetResult() *Result {
	return p.result
}

func (p *listPicker) IsDone() bool {
	return p.done
}

func (p *listPicker) Init() tea.Cmd {
	return nil
}

func (p *listPicker) Update(msg tea.Msg) (Picker, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		// Only handle these keys when not filtering
		if p.list.FilterState() != list.Filtering {
			// Handle selection with enter
			if msg.String() == "enter" {
				if i, ok := p.list.SelectedItem().(listItem); ok {
					p.result = &Result{ID: i.id, Title: i.title}
					p.done = true
					return p, nil
				}
			}

			// Handle q to quit
			if msg.String() == "q" {
				p.done = true
				return p, nil
			}

			// Handle number keys 0-9 for fast selection
			if idx, ok := parseNumberKey(msg.String()); ok {
				items := p.list.Items()
				if idx < len(items) {
					p.list.Select(idx)
					if i, ok := p.list.SelectedItem().(listItem); ok {
						p.result = &Result{ID: i.id, Title: i.title}
						p.done = true
						return p, nil
					}
				}
			}
		}

		// Handle cancellation (works in both filtering and normal mode)
		if msg.String() == "esc" || msg.String() == "ctrl+c" {
			p.done = true
			return p, nil
		}
	case tea.WindowSizeMsg:
		p.list.SetSize(msg.Width, msg.Height)
	}

	var cmd tea.Cmd
	p.list, cmd = p.list.Update(msg)
	return p, cmd
}

// parseNumberKey converts a key string to an index (0-9)
func parseNumberKey(key string) (int, bool) {
	if len(key) != 1 {
		return 0, false
	}
	if key[0] >= '0' && key[0] <= '9' {
		return int(key[0] - '0'), true
	}
	return 0, false
}

func (p *listPicker) View() tea.View {
	view := tea.NewView(p.list.View())
	// Enable alternate screen buffer so picker appears fullscreen
	// and disappears completely when closed without polluting scrollback
	view.AltScreen = true
	return view
}
