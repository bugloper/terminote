package app

import (
	"context"
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
)

type pickerMode int

const (
	pickCommand pickerMode = iota
	pickProject
	pickSearch
)

type command struct {
	name, key string
	run       func(m *Model) tea.Cmd
}

func form(open func(*Model)) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd { open(m); return nil }
}

func visit(k screens.Kind) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd { return m.navigate(screens.Route{Kind: k}) }
}

// allCommands is a function because the commands refer back to the palette.
func allCommands() []command {
	return []command{
		{"Create Task", "T", form(func(m *Model) { m.taskForm(nil, "") })},
		{"Create Note", "N", form(func(m *Model) { m.noteForm(nil) })},
		{"Create Project", "P", form(func(m *Model) { m.projectForm(nil) })},
		{"Create Daily Note", "D", func(m *Model) tea.Cmd { return m.openDaily(m.today().String()) }},
		{"Open Dashboard (Overview)", "", visit(screens.Overview)},
		{"Open Today", "", visit(screens.Today)},
		{"Open All Tasks", "", visit(screens.Tasks)},
		{"Open All Notes", "", visit(screens.Notes)},
		{"Open Calendar", "", visit(screens.Calendar)},
		{"Open Daily Notes", "", visit(screens.Daily)},
		{"Open Tags", "", visit(screens.Tags)},
		{"Open Archived", "", visit(screens.Archived)},
		{"Open Settings", "", visit(screens.Settings)},
		{"Search", "/", func(m *Model) tea.Cmd { return m.openSearch() }},
		{"Switch Project", "", form((*Model).openProjects)},
		{"Create Backup", "", func(m *Model) tea.Cmd {
			return m.doThen(func(ctx context.Context) messages.Done {
				path, err := m.opts.Backup.Create(ctx, "")
				return messages.Done{Notice: "Backup saved to " + path, Err: err}
			})
		}},
		{"Export Workspace", "", func(m *Model) tea.Cmd {
			return m.doThen(func(ctx context.Context) messages.Done {
				path, err := m.opts.Backup.Export(ctx, "")
				return messages.Done{Notice: "Exported to " + path, Err: err}
			})
		}},
		{"Switch Theme", "t", form(func(m *Model) { m.followTheme = false; m.setTheme(!m.dark) })},
		{"Keyboard Shortcuts", "?", form(func(m *Model) { m.help, m.helpScroll = true, 0 })},
		{"Quit", "q", (*Model).quit},
	}
}

func (m *Model) openPalette() tea.Cmd {
	m.picker, m.picking = components.NewPicker("Command palette", "Type a command, project or note"), pickCommand
	m.picker.Message = "Nothing matches"
	m.recents = nil
	m.fillPicker()
	return m.loadRecents(search.RecentCommand)
}

func (m *Model) openProjects() {
	m.picker, m.picking = components.NewPicker("Switch project", "Type a project name"), pickProject
	m.picker.Message = "No projects match"
	m.fillPicker()
}

func (m *Model) openSearch() tea.Cmd {
	m.picker, m.picking = components.NewPicker("Search", "Search projects, tasks, notes and tags"), pickSearch
	m.picker.Preview = true
	m.recents = nil
	m.fillPicker()
	return m.loadRecents(search.RecentSearch)
}

func (m *Model) loadRecents(kind string) tea.Cmd {
	return func() tea.Msg {
		values, err := m.opts.Search.Recent(m.ctx, kind)
		if err != nil {
			m.opts.Logger.Error("load recents", "error", err)
		}
		return messages.Recents{Kind: kind, Values: values}
	}
}

func (m *Model) onRecents(msg messages.Recents) {
	wanted := map[pickerMode]string{pickCommand: search.RecentCommand, pickSearch: search.RecentSearch}[m.picking]
	if m.picker == nil || msg.Kind != wanted {
		return
	}
	m.recents = msg.Values
	if m.picker.Query() == "" {
		m.fillPicker()
	}
}

// fillPicker computes the list for modes that need no database query.
func (m *Model) fillPicker() {
	q := m.picker.Query()
	var items []components.PickItem
	switch m.picking {
	case pickCommand:
		ordered := allCommands()
		rank := func(c command) int {
			if i := slices.Index(m.recents, c.name); i >= 0 {
				return i
			}
			return len(m.recents)
		}
		slices.SortStableFunc(ordered, func(a, b command) int { return rank(a) - rank(b) })
		for _, c := range ordered {
			items = append(items, components.PickItem{Icon: "›", Label: c.name, Hint: c.key, Value: c})
		}
		if q != "" {
			items = append(items, m.projectItems()...)
			for _, n := range m.data.LiveNotes() {
				items = append(items, components.PickItem{Icon: "≡", Label: n.Title, Hint: "note", Value: screens.Route{Kind: screens.Note, ID: n.ID}})
			}
		}
	case pickProject:
		items = m.projectItems()
	case pickSearch:
		if q != "" {
			return // results arrive from the database
		}
		for _, r := range m.recents {
			items = append(items, components.PickItem{Icon: "↺", Label: r, Hint: "recent", Value: r})
		}
		m.picker.Message = "Every word must match; the start of a word is enough"
		m.picker.SetItems(items)
		return
	}
	m.picker.SetItems(search.Rank(q, items, func(i components.PickItem) string { return i.Label }))
}

func (m *Model) projectItems() []components.PickItem {
	var items []components.PickItem
	for _, p := range m.data.LiveProjects() {
		items = append(items, components.PickItem{Icon: "●", Label: p.Name, Hint: "project", Value: screens.Route{Kind: screens.Project, ID: p.ID}})
	}
	return items
}

func (m *Model) updatePicker(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(k, keymap.Back), key.Matches(k, keymap.Palette):
			m.picker = nil
			return nil
		case key.Matches(k, keymap.Open):
			if item, ok := m.picker.Current(); ok {
				return m.pick(item)
			}
			return nil
		}
	}
	changed, cmd := m.picker.Update(msg)
	if !changed {
		return cmd
	}
	if m.picking == pickSearch {
		return tea.Batch(cmd, m.search())
	}
	m.fillPicker()
	return cmd
}

func (m *Model) search() tea.Cmd {
	m.searchSeq++ // whatever is still running is out of date
	q, seq := m.picker.Query(), m.searchSeq
	if q == "" {
		m.fillPicker()
		return nil
	}
	return func() tea.Msg {
		hits, err := m.opts.Search.Search(m.ctx, q, 50)
		return messages.SearchDone{Seq: seq, Hits: hits, Err: err}
	}
}

func (m *Model) onSearchDone(msg messages.SearchDone) {
	if m.picker == nil || m.picking != pickSearch || msg.Seq != m.searchSeq {
		return
	}
	m.picker.Message = "No results"
	if msg.Err != nil {
		m.picker.Message = m.explain(msg.Err)
	}
	icons := map[string]string{"project": "●", "task": "✓", "note": "≡", "tag": "#"}
	var items []components.PickItem
	for _, h := range msg.Hits {
		items = append(items, components.PickItem{Icon: icons[h.Kind], Label: h.Title, Hint: h.Kind, Preview: h.Snippet,
			Value: screens.Route{Kind: screens.Kind(h.Kind), ID: h.ID}})
	}
	m.picker.SetItems(items)
}

func (m *Model) pick(item components.PickItem) tea.Cmd {
	switch v := item.Value.(type) {
	case string: // a recent search
		m.picker.SetQuery(v)
		return m.search()
	case command:
		m.picker = nil
		return tea.Batch(m.remember(search.RecentCommand, v.name), v.run(m))
	case screens.Route:
		q, searching := m.picker.Query(), m.picking == pickSearch
		m.picker = nil
		cmd := m.navigate(v)
		if searching {
			return tea.Batch(m.remember(search.RecentSearch, q), cmd)
		}
		return cmd
	}
	return nil
}

func (m *Model) remember(kind, value string) tea.Cmd {
	return func() tea.Msg {
		if err := m.opts.Search.Remember(m.ctx, kind, value); err != nil {
			m.opts.Logger.Error("remember", "error", err)
		}
		return nil
	}
}
