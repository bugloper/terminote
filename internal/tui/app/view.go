package app

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/screens"
)

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "TermiNote"
	if m.cfg.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	// Leave the terminal's own background alone unless the theme clashes.
	if m.dark != m.terminalDark {
		v.BackgroundColor = m.styles.Background
	}
	return v
}

func (m *Model) render() string {
	if m.width <= 0 || m.height <= 0 {
		return "" // the size is not known yet
	}
	if m.tooSmall() {
		lines := components.Wrap("Terminal too small. Please enlarge it, or press ctrl+c to quit.", m.width)
		out := make([]string, m.height)
		for i := range out {
			if i < len(lines) {
				out[i] = lines[i]
			}
			out[i] = m.styles.Text.Render(components.Fit(out[i], m.width))
		}
		return strings.Join(out, "\n")
	}
	l := m.layout()
	var columns []string
	for p := range panelCount {
		if l.visible(p) {
			columns = append(columns, m.panelView(p, l))
		}
	}
	screen := lipgloss.JoinHorizontal(lipgloss.Top, columns...) + "\n" + m.statusBar()
	switch {
	case m.confirm != nil:
		return components.Overlay(m.styles, screen, m.confirmView(), m.width, m.height)
	case m.form != nil:
		return components.Overlay(m.styles, screen, m.form.View(m.styles, m.width-4, m.height), m.width, m.height)
	case m.picker != nil:
		return components.Overlay(m.styles, screen, m.picker.View(m.styles, m.width-2, m.height-1), m.width, m.height)
	case m.help:
		return components.Overlay(m.styles, screen, m.helpView(), m.width, m.height)
	}
	return screen
}

func (m *Model) panelView(p panel, l layout) string {
	r, focused := l[p], m.focus == p
	if p == mainPanel && m.route.Kind == screens.Note {
		title, lines := m.noteView(l)
		return components.Panel(m.styles, title, lines, 0, r.w, r.h, focused)
	}
	page := m.page(p, l)
	offset, current := m.offset(p, l, page), m.current(p, page)
	lines := make([]string, 0, r.h)
	for i := offset; i < min(len(page.Lines), offset+r.h); i++ {
		if line := page.Lines[i]; line.Draw != nil {
			lines = append(lines, line.Draw(i == current, focused))
		} else {
			lines = append(lines, line.Text)
		}
	}
	return components.Panel(m.styles, page.Title, lines, 0, r.w, r.h, focused)
}

func (m *Model) statusBar() string {
	left := m.styles.Muted.Render(m.opts.Workspace.Name)
	switch {
	case m.quitting:
		left = m.styles.Muted.Render("Saving…")
	case m.notice != "" && m.failed:
		left = m.styles.Danger.Render("! " + m.notice)
	case m.notice != "":
		left = m.styles.Success.Render("✓ " + m.notice)
	case len(m.marked) > 0:
		left = m.styles.Warning.Render(screens.Plural(len(m.marked), "task") + " marked")
	}
	return components.StatusBar(m.styles, left, m.hints(), m.width)
}

// hints lists the most useful keys for what has focus.
func (m *Model) hints() []key.Binding {
	if m.writing() {
		return []key.Binding{keymap.StopWrite, keymap.Checkbox, keymap.Mode, keymap.Find, keymap.FollowLink, keymap.Palette}
	}
	hints := []key.Binding{keymap.Help}
	if m.route.Kind == screens.Note && m.focus == mainPanel {
		hints = append(hints, keymap.Write, keymap.Mode, keymap.Edit)
	} else {
		switch m.target().Kind {
		case screens.Task:
			hints = append(hints, keymap.Toggle, keymap.Edit, keymap.Open)
		case screens.Section, screens.Milestone, screens.Tag, screens.Project:
			hints = append(hints, keymap.Edit, keymap.Open)
		default:
			hints = append(hints, keymap.Open)
		}
	}
	hints = append(hints, keymap.New, keymap.Search, keymap.Palette)
	if len(m.history) > 0 {
		hints = append(hints, keymap.Back)
	}
	return append(hints, keymap.Quit)
}

func (m *Model) confirmView() string {
	width := min(60, m.width-4)
	lines := []string{""}
	for _, l := range components.Wrap(m.confirm.text, width-components.FrameWidth) {
		lines = append(lines, m.styles.Text.Render(l))
	}
	lines = append(lines, "", m.styles.Accent.Render("y")+m.styles.Muted.Render(" yes   ")+
		m.styles.Accent.Render("n")+m.styles.Muted.Render(" no"))
	return components.Panel(m.styles, "Please confirm", lines, 0, width, len(lines)+components.FrameHeight, true)
}

func (m *Model) helpView() string {
	var lines []string
	for i, g := range keymap.HelpGroups() {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.styles.Muted.Render(strings.ToUpper(g.Title)))
		for _, b := range g.Bindings {
			h := b.Help()
			lines = append(lines, m.styles.Accent.Render(components.Fit(h.Key, 14))+m.styles.Text.Render(h.Desc))
		}
	}
	height := min(len(lines)+components.FrameHeight, m.height-2)
	// Clamp here because the limit depends on the current terminal height.
	m.helpScroll = max(0, min(m.helpScroll, len(lines)+components.FrameHeight-height))
	return components.Panel(m.styles, "Shortcuts · j/k scroll · esc close", lines, m.helpScroll, min(52, m.width-4), height, true)
}
