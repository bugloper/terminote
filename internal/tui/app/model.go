// Package app is the root Bubble Tea model: it owns state, routes input and
// composes the screens.
package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/application/projects"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// Options are the model's dependencies and settings.
type Options struct {
	Projects     *projects.Service
	Workspace    workspace.Workspace
	Logger       *slog.Logger
	DatabasePath string
	Location     *time.Location
	Theme        string // auto, dark or light
	DefaultView  string
	Mouse        bool
}

// Model is the whole interface. Only Update changes it, on Bubble Tea's event
// loop; commands talk back through messages, so no locking is needed.
type Model struct {
	ctx  context.Context
	opts Options

	width, height int
	styles        styles.Styles
	dark          bool // active theme
	terminalDark  bool // the terminal's own background
	followTheme   bool // keep matching the terminal

	open    [panelCount]bool
	focus   panel
	route   screens.Route
	history []screens.Route
	// selected and scroll are per panel; each uses whichever fits its content.
	selected [panelCount]screens.Route
	scroll   [panelCount]int

	projects []project.Project
	loaded   bool
	loadSeq  int

	form       *components.Form
	help       bool
	helpScroll int
	notice     string
	failed     bool // notice is an error
	quitting   bool // quit once the save in flight has finished
}

// New returns the initial model. ctx bounds background work.
func New(ctx context.Context, opts Options) *Model {
	dark := opts.Theme != "light"
	start := screens.Route{Kind: screens.Kind(opts.DefaultView)}
	m := &Model{
		ctx: ctx, opts: opts, dark: dark, terminalDark: true,
		followTheme: opts.Theme == "auto", styles: styles.New(dark),
		open: [panelCount]bool{true, true, true}, focus: mainPanel, route: start,
	}
	m.selected[sidebar] = start
	return m
}

// Run shows the interface until the user quits.
func Run(ctx context.Context, opts Options) error {
	_, err := tea.NewProgram(New(ctx, opts), tea.WithContext(ctx)).Run()
	return err
}

func (m *Model) Init() tea.Cmd { return tea.Batch(tea.RequestBackgroundColor, m.load()) }

func (m *Model) load() tea.Cmd {
	m.loadSeq++
	seq := m.loadSeq
	return func() tea.Msg {
		ps, err := m.opts.Projects.List(m.ctx)
		return messages.ProjectsLoaded{Seq: seq, Projects: ps, Err: err}
	}
}

func (m *Model) create(name, description string) tea.Cmd {
	return func() tea.Msg {
		p, err := m.opts.Projects.Create(m.ctx, name, description)
		return messages.ProjectCreated{Project: p, Err: err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.terminalDark = msg.IsDark()
		if m.followTheme {
			m.setTheme(m.terminalDark)
		}
	case messages.ProjectsLoaded:
		m.onLoaded(msg)
	case messages.ProjectCreated:
		return m, m.onCreated(msg)
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case tea.PasteMsg:
		if m.form != nil {
			_, cmd := m.form.Update(msg)
			return m, cmd
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && m.interactive() {
			return m, m.onClick(msg.X, msg.Y)
		}
	case tea.MouseWheelMsg:
		if m.interactive() {
			m.onWheel(msg)
		}
	}
	return m, nil
}

func (m *Model) onLoaded(msg messages.ProjectsLoaded) {
	if msg.Seq != m.loadSeq {
		return // superseded by a newer load
	}
	if msg.Err != nil {
		m.opts.Logger.Error("load projects", "error", msg.Err)
		m.fail("Could not load projects. Press r to retry; details are in terminote.log")
		return
	}
	m.projects, m.loaded = msg.Projects, true
	if m.failed {
		m.notice, m.failed = "", false
	}
}

func (m *Model) onCreated(msg messages.ProjectCreated) tea.Cmd {
	if m.form == nil {
		return nil
	}
	m.form.Busy = false
	if msg.Err != nil {
		m.quitting = false // stay, so the text is not lost
		var invalid *domain.ValidationError
		if errors.As(msg.Err, &invalid) {
			m.form.Err = invalid.Error()
		} else {
			m.opts.Logger.Error("create project", "error", msg.Err)
			m.form.Err = "Could not save. Press enter to retry"
		}
		return nil
	}
	m.form = nil
	if m.quitting {
		return tea.Quit
	}
	// Show the project immediately; the reload then restores sort order.
	m.projects = append(m.projects, msg.Project)
	m.navigate(screens.Route{Kind: screens.Project, ProjectID: msg.Project.ID})
	m.focus = mainPanel
	m.notice, m.failed = "Created "+msg.Project.Name, false
	return m.load()
}

func (m *Model) tooSmall() bool    { return m.width < minWidth || m.height < minHeight }
func (m *Model) interactive() bool { return m.form == nil && !m.help && !m.tooSmall() }

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	if key.Matches(msg, keymap.ForceQuit) {
		if m.form != nil && m.form.Busy && !m.quitting {
			m.quitting = true // a second press quits regardless
			return nil
		}
		return tea.Quit
	}
	switch {
	case m.tooSmall():
		return nil // nothing is visible to act on
	case m.form != nil:
		return m.onFormKey(msg)
	case m.help:
		m.onHelpKey(msg)
		return nil
	}

	m.notice, m.failed = "", false
	switch {
	case key.Matches(msg, keymap.Quit):
		return tea.Quit
	case key.Matches(msg, keymap.Help):
		m.help, m.helpScroll = true, 0
	case key.Matches(msg, keymap.New):
		m.openForm()
	case key.Matches(msg, keymap.Refresh):
		return m.load()
	case key.Matches(msg, keymap.ToggleTheme):
		m.followTheme = false
		m.setTheme(!m.dark)
	case key.Matches(msg, keymap.ToggleSidebar):
		m.toggle(sidebar)
	case key.Matches(msg, keymap.ToggleDetails):
		m.toggle(details)
	case key.Matches(msg, keymap.NextPanel):
		m.cycleFocus(1, true)
	case key.Matches(msg, keymap.PrevPanel):
		m.cycleFocus(-1, true)
	case key.Matches(msg, keymap.Right):
		m.cycleFocus(1, false)
	case key.Matches(msg, keymap.Left):
		m.cycleFocus(-1, false)
	case key.Matches(msg, keymap.Down):
		m.move(m.focus, 1)
	case key.Matches(msg, keymap.Up):
		m.move(m.focus, -1)
	case key.Matches(msg, keymap.Top):
		m.move(m.focus, -1<<20)
	case key.Matches(msg, keymap.Bottom):
		m.move(m.focus, 1<<20)
	case key.Matches(msg, keymap.Open):
		m.activate(m.focus)
	case key.Matches(msg, keymap.Back):
		m.back()
	}
	return nil
}

func (m *Model) onFormKey(msg tea.KeyPressMsg) tea.Cmd {
	event, cmd := m.form.Update(msg)
	switch event {
	case components.FormCancel:
		m.form = nil
	case components.FormSubmit:
		m.form.Busy, m.form.Err = true, ""
		return m.create(m.form.Value(0), m.form.Value(1))
	}
	return cmd
}

func (m *Model) onHelpKey(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, keymap.Help, keymap.Back, keymap.Quit):
		m.help = false
	case key.Matches(msg, keymap.Down):
		m.helpScroll++
	case key.Matches(msg, keymap.Up):
		m.helpScroll--
	}
}

func (m *Model) openForm() { m.form = components.NewForm("New project", "Name", "Description") }

func (m *Model) fail(text string) { m.notice, m.failed = text, true }

func (m *Model) setTheme(dark bool) { m.dark, m.styles = dark, styles.New(dark) }

func (m *Model) layout() layout { return computeLayout(m.width, m.height, m.open, m.focus) }

// toggle hides p if it is showing and reveals it otherwise. Where there is no
// room for p next to the main panel, that means moving focus instead.
func (m *Model) toggle(p panel) {
	if m.layout().visible(p) {
		if m.focus == p {
			m.focus = mainPanel
		}
		if m.layout().visible(p) {
			m.open[p] = false
		}
		return
	}
	m.open[p] = true
	if !m.layout().visible(p) {
		m.focus = p
	}
}

func (m *Model) cycleFocus(delta int, wrap bool) {
	for p := int(m.focus) + delta; ; p += delta {
		if wrap {
			p = (p + int(panelCount)) % int(panelCount)
		} else if p < 0 || p >= int(panelCount) {
			return
		}
		if m.open[p] {
			m.focus = panel(p)
			return
		}
	}
}

func (m *Model) navigate(r screens.Route) {
	m.selected[sidebar] = r
	if r == m.route {
		return
	}
	m.history = append(m.history, m.route)
	m.show(r)
}

func (m *Model) back() {
	if n := len(m.history); n > 0 {
		r := m.history[n-1]
		m.history = m.history[:n-1]
		m.selected[sidebar] = r
		m.show(r)
	}
}

func (m *Model) show(r screens.Route) {
	m.route = r
	m.scroll[mainPanel], m.scroll[details] = 0, 0
}

// page builds the content of p for its current size.
func (m *Model) page(p panel, l layout) screens.Page {
	c := screens.Context{
		Styles: m.styles, Workspace: m.opts.Workspace, DatabasePath: m.opts.DatabasePath,
		Location: m.opts.Location, Projects: m.projects, Loaded: m.loaded,
		Width: l[p].w - components.FrameWidth, Focused: m.focus == p, Selected: m.selected[p],
	}
	switch p {
	case sidebar:
		return screens.Sidebar(c, m.route)
	case details:
		c.Selected = m.selected[mainPanel]
		return screens.Details(c, m.route)
	default:
		return screens.Main(c, m.route)
	}
}

// offset is the first visible line of p.
func (m *Model) offset(p panel, l layout, page screens.Page) int {
	rows := l[p].h - components.FrameHeight
	if i := page.Selected(m.selected[p]); i >= 0 {
		return components.ScrollOffset(len(page.Lines), rows, page.Items[i].Line)
	}
	return max(0, min(m.scroll[p], len(page.Lines)-rows))
}

// move shifts the selection of p, or scrolls it if it has nothing to select.
func (m *Model) move(p panel, delta int) {
	l := m.layout()
	page := m.page(p, l)
	if i := page.Selected(m.selected[p]); i >= 0 {
		i = max(0, min(i+delta, len(page.Items)-1))
		m.selected[p] = page.Items[i].Route
		if p == mainPanel {
			m.scroll[details] = 0
		}
		return
	}
	rows := l[p].h - components.FrameHeight
	m.scroll[p] = max(0, min(m.offset(p, l, page)+delta, len(page.Lines)-rows))
}

func (m *Model) activate(p panel) {
	page := m.page(p, m.layout())
	i := page.Selected(m.selected[p])
	if i < 0 {
		return
	}
	r := page.Items[i].Route
	if r.Kind == screens.NewProject {
		m.openForm()
		return
	}
	m.navigate(r)
	m.focus = mainPanel
}

func (m *Model) panelAt(l layout, x, y int) (panel, bool) {
	for p, r := range l {
		if r.contains(x, y) {
			return panel(p), true
		}
	}
	return 0, false
}

// onClick focuses a panel and selects the row. A sidebar row opens at once;
// elsewhere a click on the row already selected opens it.
func (m *Model) onClick(x, y int) tea.Cmd {
	l := m.layout()
	p, ok := m.panelAt(l, x, y)
	if !ok {
		return nil
	}
	page := m.page(p, l)
	line := m.offset(p, l, page) + y - l[p].y - 1
	wasFocused := m.focus == p
	m.focus = p
	if y == l[p].y || y == l[p].y+l[p].h-1 {
		return nil // the border
	}
	current := page.Selected(m.selected[p])
	for i, item := range page.Items {
		if item.Line != line {
			continue
		}
		m.selected[p] = item.Route
		if p == sidebar || (wasFocused && i == current) {
			m.activate(p)
		}
		break
	}
	return nil
}

func (m *Model) onWheel(msg tea.MouseWheelMsg) {
	p, ok := m.panelAt(m.layout(), msg.X, msg.Y)
	if !ok {
		return
	}
	switch msg.Button {
	case tea.MouseWheelDown:
		m.move(p, 1)
	case tea.MouseWheelUp:
		m.move(p, -1)
	}
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "TermiNote"
	if m.opts.Mouse {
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
		if !l.visible(p) {
			continue
		}
		page := m.page(p, l)
		columns = append(columns, components.Panel(m.styles, page.Title, page.Lines,
			m.offset(p, l, page), l[p].w, l[p].h, m.focus == p))
	}
	screen := lipgloss.JoinHorizontal(lipgloss.Top, columns...) + "\n" + m.statusBar()
	switch {
	case m.form != nil:
		return components.Overlay(m.styles, screen, m.form.View(m.styles, m.width-4), m.width, m.height)
	case m.help:
		return components.Overlay(m.styles, screen, m.helpView(), m.width, m.height)
	}
	return screen
}

func (m *Model) statusBar() string {
	left := m.styles.Muted.Render(m.opts.Workspace.Name)
	if m.notice != "" {
		left = m.styles.Success.Render("✓ " + m.notice)
		if m.failed {
			left = m.styles.Danger.Render("! " + m.notice)
		}
	}
	hints := []key.Binding{keymap.Help, keymap.New}
	if m.focus != details {
		hints = append(hints, keymap.Open)
	}
	if len(m.history) > 0 {
		hints = append(hints, keymap.Back)
	}
	hints = append(hints, keymap.NextPanel, keymap.Quit)
	return components.StatusBar(m.styles, left, hints, m.width)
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
			lines = append(lines, m.styles.Accent.Render(components.Fit(h.Key, 11))+m.styles.Text.Render(h.Desc))
		}
	}
	height := min(len(lines)+components.FrameHeight, m.height-2)
	// Clamp here because the limit depends on the current terminal height.
	m.helpScroll = max(0, min(m.helpScroll, len(lines)+components.FrameHeight-height))
	return components.Panel(m.styles, "Keyboard shortcuts · esc to close", lines, m.helpScroll, min(46, m.width-4), height, true)
}
