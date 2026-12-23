// Package app is the root Bubble Tea model: it owns state, routes input and
// composes the screens.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/application/backup"
	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/application/milestones"
	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/application/projects"
	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/application/tags"
	"github.com/bugloper/terminote/internal/application/tasks"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/editor"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// Options are the model's dependencies and settings.
type Options struct {
	Projects   *projects.Service
	Milestones *milestones.Service
	Tasks      *tasks.Service
	Notes      *notes.Service
	Tags       *tags.Service
	Library    *library.Service
	Search     *search.Service
	Backup     *backup.Service

	Workspace workspace.Workspace
	Config    config.Config
	Logger    *slog.Logger
	Clipboard editor.Clipboard
	// Render turns Markdown into terminal output.
	Render func(content string, width int, dark bool) (string, error)
	Now    func() time.Time
}

// selection remembers the chosen row of a panel, and its place in case the row
// disappears.
type selection struct {
	route screens.Route
	index int
}

// Model is the whole interface. Only Update changes it, on Bubble Tea's event
// loop; commands talk back through messages, so no locking is needed.
type Model struct {
	ctx  context.Context
	opts Options
	cfg  config.Config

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
	selected [panelCount]selection
	scroll   [panelCount]int

	data    *library.Snapshot
	loaded  bool
	loadSeq int

	taskView task.View
	taskSort task.Sort
	filters  map[screens.Route]string
	marked   map[string]bool
	day      domain.Date // selected on the calendar

	doc  *document            // the open note, once loaded
	docs map[string]*document // every note that is open or still being saved

	pages [panelCount]cachedPage

	form       *components.Form
	submit     func(*components.Form) tea.Cmd
	picker     *components.Picker
	picking    pickerMode
	recents    []string
	searchSeq  int
	confirm    *confirmation
	help       bool
	helpScroll int

	notice   string
	failed   bool // notice is an error
	pending  int  // actions in flight
	quitting bool // quit once everything is saved
	lost     bool // saving failed while quitting; the next attempt may lose text
}

type confirmation struct {
	text   string
	action func() tea.Cmd
}

// New returns the initial model. ctx bounds background work.
func New(ctx context.Context, opts Options) *Model {
	cfg := opts.Config
	dark := cfg.Theme != "light"
	start := screens.Route{Kind: screens.Kind(cfg.DefaultView)}
	m := &Model{
		ctx: ctx, opts: opts, cfg: cfg, dark: dark, terminalDark: true, followTheme: cfg.Theme == "auto",
		styles: styles.New(dark), open: [panelCount]bool{true, true, true}, focus: mainPanel, route: start,
		data: &library.Snapshot{}, taskView: task.ViewAll, taskSort: task.SortManual,
		filters: map[screens.Route]string{}, marked: map[string]bool{}, docs: map[string]*document{},
	}
	m.day = m.today()
	m.selected[sidebar].route = start
	return m
}

// Run shows the interface until the user quits. Whatever ends it, text that is
// not saved yet is saved before Run returns.
func Run(ctx context.Context, opts Options) error {
	m := New(ctx, opts)
	program := tea.NewProgram(m, tea.WithContext(ctx))

	// Closing the terminal window sends SIGHUP, which would otherwise kill the
	// process before the final save.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-hangup:
			program.Quit()
		case <-finished:
		}
	}()

	_, err := program.Run()
	return errors.Join(err, m.rescue())
}

// rescue saves whatever is still unsaved, or writes it to a file if the
// database does not accept it.
func (m *Model) rescue() error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.ctx), 10*time.Second)
	defer cancel()
	var errs []error
	for _, d := range m.docs {
		if !d.dirty() {
			continue
		}
		content := d.editor.Value()
		_, err := m.opts.Notes.Save(ctx, d.note, content)
		if err == nil {
			continue
		}
		path := filepath.Join(filepath.Dir(m.cfg.Database.Path), fmt.Sprintf("recovered-%s-%s.md", d.note.ID, m.opts.Now().Format("20060102-150405")))
		if fileErr := os.WriteFile(path, []byte(content), 0o600); fileErr != nil {
			errs = append(errs, fmt.Errorf("%q could not be saved: %w", d.note.Title, errors.Join(err, fileErr)))
			continue
		}
		errs = append(errs, fmt.Errorf("%q could not be saved to the database (%w); your text is in %s", d.note.Title, err, path))
	}
	return errors.Join(errs...)
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.load(), m.autoBackup())
}

// autoBackup counts as an action, so quitting waits for it to finish.
func (m *Model) autoBackup() tea.Cmd {
	return m.do("", func(ctx context.Context) error {
		if err := m.opts.Backup.Automatic(ctx); err != nil {
			m.opts.Logger.Error("automatic backup", "error", err)
			return &userError{"The automatic backup failed; details are in terminote.log"}
		}
		return nil
	})
}

func (m *Model) now() time.Time     { return m.opts.Now().In(m.cfg.Location()) }
func (m *Model) today() domain.Date { return domain.DateOf(m.now()) }

func (m *Model) load() tea.Cmd {
	m.loadSeq++
	seq := m.loadSeq
	return func() tea.Msg {
		data, err := m.opts.Library.Load(m.ctx)
		return messages.Loaded{Seq: seq, Data: data, Err: err}
	}
}

// userError is a failure already worded for the user.
type userError struct{ text string }

func (e *userError) Error() string { return e.text }

// do runs a change in the background, then reloads. Quitting waits for it.
func (m *Model) do(notice string, change func(ctx context.Context) error) tea.Cmd {
	return m.doThen(func(ctx context.Context) messages.Done {
		return messages.Done{Notice: notice, Err: change(ctx)}
	})
}

func (m *Model) doThen(change func(ctx context.Context) messages.Done) tea.Cmd {
	m.pending++
	return func() tea.Msg { return change(m.ctx) }
}

// explain words an error for the user and logs unexpected ones.
func (m *Model) explain(err error) string {
	var invalid *domain.ValidationError
	var worded *userError
	switch {
	case errors.As(err, &invalid):
		return invalid.Error()
	case errors.As(err, &worded):
		return worded.text
	case errors.Is(err, domain.ErrNotFound):
		return "That item no longer exists"
	}
	m.opts.Logger.Error("action failed", "error", err)
	return "Something went wrong; details are in terminote.log"
}

func (m *Model) say(text string)  { m.notice, m.failed = text, false }
func (m *Model) fail(text string) { m.notice, m.failed = text, true }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	return m, tea.Batch(cmd, m.watchDocument())
}

func (m *Model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.terminalDark = msg.IsDark()
		if m.followTheme {
			m.setTheme(m.terminalDark)
		}
	case tea.KeyPressMsg:
		return m.onKey(msg)
	case tea.PasteMsg:
		return m.onPaste(msg)
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft && m.interactive() {
			return m.onClick(msg.X, msg.Y)
		}
	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseLeft && m.interactive() && m.writing() {
			m.clickEditor(msg.X, msg.Y, true)
		}
	case tea.MouseWheelMsg:
		if m.interactive() {
			m.onWheel(msg)
		}
	case messages.Loaded:
		return m.onLoaded(msg)
	case messages.Done:
		return m.onDone(msg)
	case messages.NoteOpened:
		return m.onNoteOpened(msg)
	case messages.NoteSaved:
		return m.onNoteSaved(msg)
	case messages.SaveDue:
		return m.onSaveDue(msg)
	case messages.PreviewReady:
		m.onPreview(msg)
	case messages.SearchDone:
		m.onSearchDone(msg)
	case messages.Recents:
		m.onRecents(msg)
	case messages.ConfigSaved:
		m.onConfig(msg)
	}
	return nil
}

func (m *Model) onLoaded(msg messages.Loaded) tea.Cmd {
	if msg.Seq != m.loadSeq {
		return nil // superseded by a newer load
	}
	if msg.Err != nil {
		m.opts.Logger.Error("load workspace", "error", msg.Err)
		m.fail("Could not load your data. Press r to retry; details are in terminote.log")
		return nil
	}
	m.data, m.loaded = msg.Data, true
	for id := range m.marked {
		if _, ok := m.data.Task(id); !ok {
			delete(m.marked, id)
		}
	}
	var titles []string
	for _, n := range m.data.LiveNotes() {
		titles = append(titles, n.Title)
	}
	for _, d := range m.docs {
		d.editor.SetTitles(titles)
	}
	return m.refreshDocument()
}

func (m *Model) onDone(msg messages.Done) tea.Cmd {
	m.pending = max(0, m.pending-1)
	if msg.Err != nil {
		text := m.explain(msg.Err)
		m.quitting = false // stay, so that nothing typed is lost
		if msg.Form && m.form != nil {
			m.form.Busy, m.form.Err = false, text
			return nil
		}
		m.fail(text)
		return m.load() // the screen may be out of date
	}
	if msg.Form {
		m.form = nil
	}
	if msg.Notice != "" {
		m.say(msg.Notice)
	}
	if quit := m.quitIfReady(); quit != nil {
		return quit
	}
	cmd := m.load()
	if msg.Select != nil {
		m.selected[mainPanel].route = *msg.Select
	}
	if msg.GoTo != nil {
		return tea.Batch(cmd, m.navigate(*msg.GoTo))
	}
	return cmd
}

func (m *Model) onConfig(msg messages.ConfigSaved) {
	if msg.Err != nil {
		m.opts.Logger.Error("save settings", "error", msg.Err)
		m.fail("Could not save the setting: " + msg.Err.Error())
		return
	}
	m.cfg = msg.Config
	m.followTheme = m.cfg.Theme == "auto"
	m.setTheme(m.cfg.Theme == "dark" || m.followTheme && m.terminalDark)
	for _, d := range m.docs {
		d.editor.SetVim(m.cfg.Editor.Vim)
	}
	m.say("Setting saved")
}

func (m *Model) setTheme(dark bool) {
	m.dark, m.styles = dark, styles.New(dark)
	for _, d := range m.docs {
		d.editor.SetStyles(m.styles)
	}
}

// quit leaves once all work is saved. A second request leaves at once; Run
// then still makes a last attempt to save.
func (m *Model) quit() tea.Cmd {
	if m.quitting || m.lost {
		return tea.Quit
	}
	m.quitting = true
	cmds := []tea.Cmd{m.quitIfReady()}
	for _, d := range m.docs {
		cmds = append(cmds, m.save(d))
	}
	return tea.Batch(cmds...)
}

func (m *Model) quitIfReady() tea.Cmd {
	if !m.quitting || m.pending > 0 {
		return nil
	}
	for _, d := range m.docs {
		if d.dirty() || d.saving {
			return nil
		}
	}
	return tea.Quit
}

func (m *Model) tooSmall() bool { return m.width < minWidth || m.height < minHeight }

func (m *Model) interactive() bool {
	return m.form == nil && m.picker == nil && m.confirm == nil && !m.help && !m.tooSmall()
}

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

// navigate opens a route. Rows that are not screens perform their action.
func (m *Model) navigate(r screens.Route) tea.Cmd {
	switch r.Kind {
	case screens.NewProject:
		m.projectForm(nil)
		return nil
	case screens.NewNote:
		return m.createNote(r.ID, "")
	case screens.OpenDaily:
		return m.openDaily(r.ID)
	case screens.Setting:
		return m.nextSetting(r.ID)
	case screens.Section:
		return nil
	case screens.Milestone:
		return m.toggleMilestone(r.ID)
	}
	m.selected[sidebar] = selection{route: m.sidebarRow(r)}
	m.focus = mainPanel
	if r == m.route {
		return nil
	}
	m.history = append(m.history, m.route)
	return m.show(r)
}

func (m *Model) back() tea.Cmd {
	n := len(m.history)
	if n == 0 {
		return nil
	}
	r := m.history[n-1]
	m.history = m.history[:n-1]
	m.selected[sidebar] = selection{route: m.sidebarRow(r)}
	return m.show(r)
}

// sidebarRow is the sidebar entry under which r belongs.
func (m *Model) sidebarRow(r screens.Route) screens.Route {
	projectOr := func(id string, k screens.Kind) screens.Route {
		if p, ok := m.data.Project(id); ok && p.Status != project.Archived {
			return screens.Route{Kind: screens.Project, ID: id}
		}
		return screens.Route{Kind: k}
	}
	switch r.Kind {
	case screens.Note:
		n, _ := m.data.Note(r.ID)
		if n.DailyDate != nil {
			return screens.Route{Kind: screens.Daily}
		}
		return projectOr(n.ProjectID, screens.Notes)
	case screens.Task:
		t, _ := m.data.Task(r.ID)
		return projectOr(t.ProjectID, screens.Tasks)
	case screens.Tag:
		return screens.Route{Kind: screens.Tags}
	case screens.Day:
		return screens.Route{Kind: screens.Calendar}
	}
	return r
}

func (m *Model) show(r screens.Route) tea.Cmd {
	leave := m.closeDocument()
	from := m.route
	m.route = r
	m.scroll[mainPanel], m.scroll[details] = 0, 0
	m.selected[details] = selection{}
	m.selected[mainPanel] = selection{route: from} // going back lands on the row we came from
	clear(m.marked)
	if r.Kind == screens.Note {
		return tea.Batch(leave, m.openNote(r.ID))
	}
	return leave
}

// context is what screens need to draw panel p.
func (m *Model) context(p panel, l layout) screens.Context {
	return screens.Context{
		Styles: m.styles, Workspace: m.opts.Workspace, Config: m.cfg, Data: m.data, Loaded: m.loaded,
		Now: m.now(), Width: l[p].w - components.FrameWidth, TaskView: m.taskView, TaskSort: m.taskSort,
		Filter: m.filters[m.route], Marked: m.marked, Day: m.day,
	}
}

// pageKey is everything the content of a page depends on. The selection is not
// part of it because rows are painted only when they are drawn.
type pageKey struct {
	width    int
	route    screens.Route
	target   screens.Route // details only
	open     screens.NoteText
	data     *library.Snapshot
	loaded   bool
	view     task.View
	sort     task.Sort
	filter   string
	day      domain.Date
	dark     bool
	settings config.Config
	minute   int64
}

type cachedPage struct {
	key  pageKey
	page *screens.Page
}

// page returns the content of p for its current size, rebuilding it only when
// something it shows has changed.
func (m *Model) page(p panel, l layout) *screens.Page {
	c := m.context(p, l)
	k := pageKey{
		width: c.Width, route: m.route, data: m.data, loaded: m.loaded, view: m.taskView, sort: m.taskSort,
		filter: c.Filter, day: m.day, dark: m.dark, settings: m.cfg, minute: c.Now.Unix() / 60,
	}
	if p == details {
		k.target = m.mainTarget(l)
		if m.doc != nil {
			k.open = m.doc.count()
		}
	}
	if have := m.pages[p]; have.page != nil && have.key == k {
		return have.page
	}
	var page screens.Page
	switch p {
	case sidebar:
		page = screens.Sidebar(c, m.route)
	case details:
		page = screens.Details(c, k.target, k.open)
	default:
		page = screens.Main(c, m.route)
	}
	m.pages[p] = cachedPage{k, &page}
	return &page
}

// current returns the selected line of page, or -1.
func (m *Model) current(p panel, page *screens.Page) int {
	items := page.Items()
	if len(items) == 0 {
		return -1
	}
	for _, i := range items {
		if page.Lines[i].Route == m.selected[p].route {
			return i
		}
	}
	return items[min(m.selected[p].index, len(items)-1)]
}

func (m *Model) choose(p panel, page *screens.Page, line int) {
	for n, i := range page.Items() {
		if i == line {
			m.selected[p] = selection{page.Lines[i].Route, n}
		}
	}
	if p == mainPanel {
		m.scroll[details], m.selected[details] = 0, selection{}
	}
}

// mainTarget is what the main panel is about: its selected row, or else the
// thing the whole screen shows.
func (m *Model) mainTarget(l layout) screens.Route {
	if m.route.Kind == screens.Note {
		return m.route
	}
	if !l.visible(mainPanel) {
		l[mainPanel] = l[details]
	}
	page := m.page(mainPanel, l)
	if i := m.current(mainPanel, page); i >= 0 {
		return page.Lines[i].Route
	}
	return m.route
}

// target is what an action key applies to in the focused panel.
func (m *Model) target() screens.Route {
	l := m.layout()
	if m.focus == mainPanel {
		return m.mainTarget(l)
	}
	page := m.page(m.focus, l)
	if i := m.current(m.focus, page); i >= 0 {
		return page.Lines[i].Route
	}
	return m.mainTarget(l)
}

// offset is the first visible line of p.
func (m *Model) offset(p panel, l layout, page *screens.Page) int {
	rows := l[p].h - components.FrameHeight
	if i := m.current(p, page); i >= 0 {
		if items := page.Items(); i == items[0] && i < rows {
			return 0 // show what comes before the first item
		}
		return components.ScrollOffset(len(page.Lines), rows, i)
	}
	return max(0, min(m.scroll[p], len(page.Lines)-rows))
}

// move shifts the selection of p, or scrolls it if it has nothing to select.
func (m *Model) move(p panel, delta int) {
	if p == mainPanel && m.route.Kind == screens.Note {
		m.moveInNote(delta)
		return
	}
	if p == mainPanel && m.route.Kind == screens.Calendar {
		m.day = m.day.AddDays(7 * max(-52, min(delta, 52)))
		return
	}
	l := m.layout()
	page := m.page(p, l)
	items := page.Items()
	if len(items) == 0 {
		rows := l[p].h - components.FrameHeight
		m.scroll[p] = max(0, min(m.offset(p, l, page)+delta, len(page.Lines)-rows))
		return
	}
	cur := m.current(p, page)
	for n, i := range items {
		if i == cur {
			m.choose(p, page, items[max(0, min(n+delta, len(items)-1))])
			return
		}
	}
}

func (m *Model) activate(p panel) tea.Cmd {
	if p == mainPanel {
		switch m.route.Kind {
		case screens.Note:
			m.startWriting()
			return nil
		case screens.Calendar:
			return m.navigate(screens.Route{Kind: screens.Day, ID: m.day.String()})
		}
	}
	page := m.page(p, m.layout())
	if i := m.current(p, page); i >= 0 {
		return m.navigate(page.Lines[i].Route)
	}
	return nil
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
	wasFocused := m.focus == p
	page := m.page(p, l)
	line := m.offset(p, l, page) + y - l[p].y - 1
	m.focus = p
	if y == l[p].y || y == l[p].y+l[p].h-1 {
		return nil // the border
	}
	if p == mainPanel && m.route.Kind == screens.Note {
		m.clickEditor(x, y, false)
		return nil
	}
	if m.writing() {
		m.doc.writing = false
	}
	if line >= len(page.Lines) || page.Lines[line].Route.Kind == "" {
		return nil
	}
	again := wasFocused && line == m.current(p, page)
	m.choose(p, page, line)
	if p == sidebar || again {
		return m.activate(p)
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

func (m *Model) onPaste(msg tea.PasteMsg) tea.Cmd {
	switch {
	case m.tooSmall() || m.help || m.confirm != nil:
	case m.form != nil:
		_, cmd := m.form.Update(msg)
		return cmd
	case m.picker != nil:
		return m.updatePicker(msg)
	case m.writing():
		return m.doc.editor.Update(msg)
	}
	return nil
}

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	if key.Matches(msg, keymap.ForceQuit) {
		// While text is selected, ctrl+c copies, as in most terminals.
		if m.interactive() && m.writing() && m.doc.editor.HasSelection() {
			return m.doc.editor.Update(msg)
		}
		return m.quit()
	}
	switch {
	case m.tooSmall():
		return nil // nothing is visible to act on
	case m.confirm != nil:
		return m.onConfirmKey(msg)
	case m.form != nil:
		return m.onFormKey(msg)
	case m.picker != nil:
		return m.updatePicker(msg)
	case m.help:
		m.onHelpKey(msg)
		return nil
	}
	m.notice, m.failed, m.lost, m.quitting = "", false, false, false
	if m.route.Kind == screens.Note && m.focus == mainPanel {
		if cmd, handled := m.onNoteKey(msg); handled {
			return cmd
		}
	}
	if m.route.Kind == screens.Calendar && m.focus == mainPanel && m.onCalendarKey(msg) {
		return nil
	}
	return m.onCommandKey(msg)
}

func (m *Model) onCalendarKey(msg tea.KeyPressMsg) bool {
	month := func(delta int) {
		first := domain.Date{Year: m.day.Year, Month: m.day.Month, Day: 1}
		last := domain.DateOf(first.Time().AddDate(0, delta+1, -1)) // of the new month
		last.Day = min(last.Day, m.day.Day)
		m.day = last
	}
	switch {
	case key.Matches(msg, keymap.DayLeft):
		m.day = m.day.AddDays(-1)
	case key.Matches(msg, keymap.DayRight):
		m.day = m.day.AddDays(1)
	case key.Matches(msg, keymap.PrevMonth), key.Matches(msg, keymap.PageUp):
		month(-1)
	case key.Matches(msg, keymap.NextMonth), key.Matches(msg, keymap.PageDown):
		month(1)
	case key.Matches(msg, keymap.Top):
		m.day = m.today()
	default:
		return false
	}
	return true
}

func (m *Model) onConfirmKey(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(msg, keymap.Yes):
		action := m.confirm.action
		m.confirm = nil
		return action()
	case key.Matches(msg, keymap.No):
		m.confirm = nil
	}
	return nil
}

func (m *Model) onFormKey(msg tea.KeyPressMsg) tea.Cmd {
	event, cmd := m.form.Update(msg)
	switch event {
	case components.FormCancel:
		m.form = nil
	case components.FormSubmit:
		return m.submit(m.form)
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
	case key.Matches(msg, keymap.PageDown):
		m.helpScroll += 10
	case key.Matches(msg, keymap.PageUp):
		m.helpScroll -= 10
	}
}
