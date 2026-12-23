package app

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/editor"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
)

const (
	maxUnsaved   = 5 * time.Second // save at least this often during steady typing
	retryAfter   = 5 * time.Second
	splitMinimum = 60 // cells needed to show text and preview side by side
)

// document is a note being read or written. It outlives its screen while it
// still has text to save, so a slow or failing save never loses anything.
type document struct {
	note   note.Note // as last stored
	editor editor.Editor
	mode   string // edit, preview or split

	writing      bool // keys go to the editor
	seenVersion  int  // last version noticed by watchDocument
	savedVersion int
	unsavedSince time.Time
	saving       bool
	savedAt      time.Time
	failed       bool

	preview    []string
	previewKey messages.PreviewKey
	rendering  bool

	counted     int // version that text describes
	text        screens.NoteText
	textIsKnown bool
}

func (d *document) dirty() bool { return d.editor.Version() != d.savedVersion }

func (d *document) count() screens.NoteText {
	if v := d.editor.Version(); !d.textIsKnown || d.counted != v {
		words, chars := note.Count(d.editor.Value())
		d.text, d.counted, d.textIsKnown = screens.NoteText{ID: d.note.ID, Words: words, Chars: chars}, v, true
	}
	return d.text
}

// writing reports whether keys go to the text editor.
func (m *Model) writing() bool {
	return m.doc != nil && m.doc.writing && m.focus == mainPanel && m.route.Kind == screens.Note
}

func (m *Model) openNote(id string) tea.Cmd {
	if d, ok := m.docs[id]; ok { // still being saved: its text is the newest
		m.doc = d
		return nil
	}
	return func() tea.Msg {
		n, err := m.opts.Notes.Get(m.ctx, id)
		if err != nil {
			n.ID = id
		}
		return messages.NoteOpened{Note: n, Err: err}
	}
}

func (m *Model) onNoteOpened(msg messages.NoteOpened) tea.Cmd {
	if m.route != (screens.Route{Kind: screens.Note, ID: msg.Note.ID}) {
		return nil // the user has moved on
	}
	if msg.Err != nil {
		m.fail(m.explain(msg.Err))
		return m.back()
	}
	if d := m.docs[msg.Note.ID]; d != nil { // a refresh after an outside change
		if d.dirty() || d.saving {
			return nil // saving will notice the conflict and keep both versions
		}
		if d.note.Revision != msg.Note.Revision {
			d.editor.SetValue(msg.Note.Content)
			d.savedVersion = d.editor.Version()
			d.seenVersion = d.savedVersion
		}
		d.note, m.doc = msg.Note, d
		return nil
	}
	ed := editor.New(m.opts.Clipboard)
	ed.SetStyles(m.styles)
	ed.SetVim(m.cfg.Editor.Vim)
	ed.SetValue(msg.Note.Content)
	var titles []string
	for _, n := range m.data.LiveNotes() {
		titles = append(titles, n.Title)
	}
	ed.SetTitles(titles)
	d := &document{note: msg.Note, editor: ed, mode: m.cfg.Editor.Mode, seenVersion: ed.Version(), savedVersion: ed.Version()}
	d.writing = msg.Note.Content == "" && d.mode != "preview" // a new note is there to be written
	m.docs[msg.Note.ID], m.doc = d, d
	return nil
}

// refreshDocument re-reads the open note if it changed outside the editor.
func (m *Model) refreshDocument() tea.Cmd {
	if m.doc == nil || m.doc.dirty() || m.doc.saving {
		return nil
	}
	n, ok := m.data.Note(m.doc.note.ID)
	if !ok || n.Revision == m.doc.note.Revision {
		if ok { // properties may have changed
			n.Content = m.doc.note.Content
			m.doc.note = n
		}
		return nil
	}
	return func() tea.Msg {
		fresh, err := m.opts.Notes.Get(m.ctx, n.ID)
		if err != nil {
			return nil // deleted just now; the screen will say so
		}
		return messages.NoteOpened{Note: fresh}
	}
}

// closeDocument leaves the open note, saving it in the background.
func (m *Model) closeDocument() tea.Cmd {
	d := m.doc
	m.doc = nil
	if d == nil {
		return nil
	}
	d.writing = false
	if !d.dirty() && !d.saving {
		delete(m.docs, d.note.ID)
		return nil
	}
	return m.save(d)
}

// save stores the current text unless a save is already running; that one is
// followed by another if more was typed.
func (m *Model) save(d *document) tea.Cmd {
	if d.saving || !d.dirty() {
		return nil
	}
	d.saving = true
	base, content, version := d.note, d.editor.Value(), d.editor.Version()
	return func() tea.Msg {
		saved, err := m.opts.Notes.Save(m.ctx, base, content)
		return messages.NoteSaved{ID: base.ID, Version: version, Saved: saved, Err: err}
	}
}

func (m *Model) onNoteSaved(msg messages.NoteSaved) tea.Cmd {
	d := m.docs[msg.ID]
	if d == nil {
		return nil // the note was deleted meanwhile
	}
	d.saving = false
	if msg.Err != nil {
		m.opts.Logger.Error("save note", "note", msg.ID, "error", msg.Err)
		d.failed = true
		text := "Could not save “" + d.note.Title + "”. Your text is kept and saving will be retried"
		if m.quitting {
			text = "Could not save “" + d.note.Title + "”. ctrl+c again quits and puts the text in a recovery file"
			m.quitting, m.lost = false, true
		}
		m.fail(text)
		return tea.Tick(retryAfter, func(time.Time) tea.Msg { return messages.SaveDue{ID: msg.ID, Version: -1} })
	}
	d.failed, d.savedVersion, d.savedAt = false, msg.Version, m.now()
	d.note = msg.Saved.Note
	if msg.Saved.Copied {
		delete(m.docs, msg.ID)
		m.docs[d.note.ID] = d
		if m.route == (screens.Route{Kind: screens.Note, ID: msg.ID}) {
			m.route.ID = d.note.ID
		}
		m.fail("The note was changed or deleted elsewhere, so your version was saved as “" + d.note.Title + "”")
	}
	if d.dirty() {
		if d != m.doc || m.quitting {
			return m.save(d)
		}
		d.unsavedSince = m.now()
		return m.saveLater(d)
	}
	if d != m.doc {
		delete(m.docs, d.note.ID)
	}
	if quit := m.quitIfReady(); quit != nil {
		return quit
	}
	return m.load() // links, search and dates have changed
}

func (m *Model) saveLater(d *document) tea.Cmd {
	id, version := d.note.ID, d.editor.Version()
	return tea.Tick(m.cfg.Editor.AutosaveInterval, func(time.Time) tea.Msg { return messages.SaveDue{ID: id, Version: version} })
}

func (m *Model) onSaveDue(msg messages.SaveDue) tea.Cmd {
	d := m.docs[msg.ID]
	if d == nil || msg.Version >= 0 && msg.Version != d.editor.Version() {
		return nil // typing went on; a later timer is running
	}
	return m.save(d)
}

// watchDocument runs after every message: it notices edits, schedules the
// autosave and keeps the preview current.
func (m *Model) watchDocument() tea.Cmd {
	d := m.doc
	if d == nil {
		return nil
	}
	var cmds []tea.Cmd
	if v := d.editor.Version(); v != d.seenVersion {
		if d.seenVersion == d.savedVersion || d.unsavedSince.IsZero() {
			d.unsavedSince = m.now()
		}
		d.seenVersion = v
		if m.cfg.Editor.Autosave {
			if m.now().Sub(d.unsavedSince) > maxUnsaved {
				d.unsavedSince = m.now()
				cmds = append(cmds, m.save(d))
			}
			cmds = append(cmds, m.saveLater(d))
		}
	}
	if _, width := m.noteColumns(); width > 0 && !d.rendering {
		want := messages.PreviewKey{ID: d.note.ID, Version: d.editor.Version(), Width: width, Dark: m.dark}
		if want != d.previewKey {
			d.rendering = true
			content := d.editor.Value()
			cmds = append(cmds, func() tea.Msg {
				out, err := m.opts.Render(content, want.Width, want.Dark)
				return messages.PreviewReady{Key: want, Lines: strings.Split(out, "\n"), Err: err}
			})
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) onPreview(msg messages.PreviewReady) {
	d := m.docs[msg.Key.ID]
	if d == nil {
		return
	}
	d.rendering, d.previewKey, d.preview = false, msg.Key, msg.Lines
	if msg.Err != nil {
		m.opts.Logger.Error("render preview", "error", msg.Err)
		d.preview = []string{"The preview could not be rendered."}
	}
}

// noteColumns returns the widths of the text and of the preview; either may be
// zero.
func (m *Model) noteColumns() (text, preview int) {
	inner := m.layout()[mainPanel].w - components.FrameWidth
	if m.doc == nil || inner <= 0 {
		return max(0, inner), 0
	}
	switch m.doc.mode {
	case "preview":
		return 0, inner
	case "split":
		if inner >= splitMinimum {
			half := (inner - 3) / 2
			return inner - 3 - half, half
		}
	}
	return inner, 0
}

func (m *Model) startWriting() {
	if m.doc == nil {
		return
	}
	if m.doc.mode == "preview" {
		m.doc.mode = "edit"
	}
	m.doc.writing = true
}

// onNoteKey handles keys while the note has focus; handled is false for keys
// that mean the same as on every other screen.
func (m *Model) onNoteKey(msg tea.KeyPressMsg) (cmd tea.Cmd, handled bool) {
	d := m.doc
	if d == nil {
		return nil, false
	}
	switch {
	case key.Matches(msg, keymap.Palette):
		return nil, false
	case key.Matches(msg, keymap.Save):
		if !d.dirty() {
			m.say("Already saved")
		}
		return m.save(d), true
	case key.Matches(msg, keymap.Mode):
		d.mode = map[string]string{"edit": "preview", "preview": "split", "split": "edit"}[d.mode]
		d.writing = d.writing && d.mode != "preview"
		if _, preview := m.noteColumns(); d.mode == "split" && preview == 0 {
			m.say("Too narrow for a split; esc, then [ or ] hides a side panel")
		}
		return nil, true
	case key.Matches(msg, keymap.FollowLink):
		title, ok := d.editor.LinkAtCursor()
		if !ok {
			m.fail("There is no [[link]] at the cursor")
			return nil, true
		}
		if n, ok := m.data.NoteByTitle(title); ok {
			return m.navigate(screens.Route{Kind: screens.Note, ID: n.ID}), true
		}
		return m.createNote(title, d.note.ProjectID), true
	case d.writing && key.Matches(msg, keymap.Back):
		if !d.editor.Escape() {
			d.writing = false
		}
		return nil, true
	case d.writing:
		return d.editor.Update(msg), true
	case key.Matches(msg, keymap.Write):
		m.startWriting()
		return nil, true
	case key.Matches(msg, keymap.Find, keymap.Replace):
		m.startWriting()
		return d.editor.Update(msg), true
	case key.Matches(msg, keymap.Toggle) && d.mode != "preview":
		if !d.editor.ToggleCheckbox() {
			m.fail("The cursor is not on a checklist item")
		}
		return nil, true
	}
	return nil, false
}

func (m *Model) moveInNote(delta int) {
	switch {
	case m.doc == nil:
	case m.doc.mode == "preview":
		rows := m.noteRows()
		m.scroll[mainPanel] = max(0, min(m.scroll[mainPanel]+delta, len(m.doc.preview)-rows))
	default:
		m.doc.editor.MoveLines(delta)
	}
}

// noteRows is the height of the text area; the last line shows the status.
func (m *Model) noteRows() int { return m.layout()[mainPanel].h - components.FrameHeight - 1 }

func (m *Model) clickEditor(x, y int, extend bool) {
	l := m.layout()[mainPanel]
	text, _ := m.noteColumns()
	x, y = x-l.x-2, y-l.y-1
	if m.doc == nil || y < 0 || y >= m.noteRows() || x < 0 || x >= text {
		return
	}
	m.startWriting()
	m.doc.editor.Click(x, y, extend)
}

// noteView draws the open note: its text, preview or both, and a status line.
func (m *Model) noteView(l layout) (title string, lines []string) {
	d := m.doc
	if d == nil {
		n, _ := m.data.Note(m.route.ID)
		return n.Title, []string{m.styles.Muted.Render("Loading…")}
	}
	rows := m.noteRows()
	textWidth, previewWidth := m.noteColumns()
	var left, right []string
	if textWidth > 0 {
		left = d.editor.View(textWidth, rows, m.writing())
	}
	if previewWidth > 0 {
		offset := m.scroll[mainPanel]
		if textWidth > 0 { // follow the cursor
			offset = int(d.editor.Progress() * float64(max(0, len(d.preview)-rows)))
		}
		offset = max(0, min(offset, len(d.preview)-rows))
		for i := range rows {
			line := ""
			if n := offset + i; n < len(d.preview) {
				line = d.preview[n]
			}
			right = append(right, components.Fit(line, previewWidth))
		}
	}
	for i := range rows {
		switch {
		case left == nil:
			lines = append(lines, right[i])
		case right == nil:
			lines = append(lines, left[i])
		default:
			lines = append(lines, left[i]+m.styles.Faint.Render(" │ ")+right[i])
		}
	}
	state := m.styles.Muted.Render("Saved")
	switch {
	case d.failed:
		state = m.styles.Danger.Render("Not saved, retrying")
	case d.saving:
		state = m.styles.Muted.Render("Saving…")
	case d.dirty():
		state = m.styles.Warning.Render("● Unsaved")
	case !d.savedAt.IsZero():
		state = m.styles.Success.Render("Saved " + d.savedAt.Format("15:04"))
	}
	info := d.count()
	inner := l[mainPanel].w - components.FrameWidth
	mode := strings.ToUpper(d.mode[:1]) + d.mode[1:]
	status := state + m.styles.Muted.Render("  "+mode+"  "+d.editor.Status()+"  "+screens.Plural(info.Words, "word"))
	return d.note.Title, append(lines, components.Fit(status, inner))
}

func (m *Model) createNote(title, projectID string) tea.Cmd {
	return m.doThen(func(ctx context.Context) messages.Done {
		n, err := m.opts.Notes.Create(ctx, title, projectID, "", nil)
		return messages.Done{Notice: "Created " + n.Title, GoTo: &screens.Route{Kind: screens.Note, ID: n.ID}, Err: err}
	})
}

func (m *Model) openDaily(day string) tea.Cmd {
	d, err := domain.ParseDate(day)
	if err != nil {
		return nil
	}
	return m.doThen(func(ctx context.Context) messages.Done {
		n, err := m.opts.Notes.Daily(ctx, d)
		return messages.Done{GoTo: &screens.Route{Kind: screens.Note, ID: n.ID}, Err: err}
	})
}
