package picker

import (
	"log/slog"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	titleStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FFFDF5")).
		Background(lipgloss.Color("#25A065")).
		Padding(0, 1)
)

// listItem implements the list.Item interface and wraps our Item
type listItem struct {
	title       string
	description string
	id          string
}

func (i listItem) Title() string       { return i.title }
func (i listItem) Description() string { return i.description }
func (i listItem) ID() string          { return i.id }
func (i listItem) FilterValue() string { return i.title }

// listPicker implements the Picker interface using bubbles/list
type listPicker struct {
	list   list.Model
	result *Result
	done   bool
}

func NewBubbleTea(title string, width, height int) Picker {
	slog.Info("new bubble tea list picker", "title", title, "width", width, "height", height)
	delegate := list.NewDefaultDelegate()
	l := list.New([]list.Item{}, delegate, width, height)
	return &listPicker{
		list: l,
	}
}

func (p *listPicker) SetItems(items []Item) {
	listItems := make([]list.Item, len(items))
	for i, item := range items {
		listItems[i] = listItem{
			title:       item.Title(),
			description: item.Description(),
			id:          item.ID(),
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
		// Handle selection when not filtering
		if msg.String() == "enter" && p.list.FilterState() != list.Filtering {
			if i, ok := p.list.SelectedItem().(listItem); ok {
				p.result = &Result{ID: i.id, Title: i.title}
				p.done = true
				return p, nil
			}
		}
		// Handle cancellation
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

func (p *listPicker) View() tea.View {
	view := tea.NewView(p.list.View())
	// Enable alternate screen buffer so picker appears fullscreen
	// and disappears completely when closed without polluting scrollback
	view.AltScreen = true
	return view
}
