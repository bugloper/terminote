// Package editor is a self-contained Markdown text editor for Bubble Tea. It
// knows nothing about notes storage or the screens around it.
package editor

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// Editor is what the rest of the interface relies on, so the implementation
// can be replaced without touching the screens.
type Editor interface {
	// SetValue loads a document and forgets the history of the previous one.
	SetValue(text string)
	Value() string
	// Version increases with every change to the text.
	Version() int
	// Update handles a key press or paste while the editor has focus.
	Update(msg tea.Msg) tea.Cmd
	// Escape closes whatever is open; false means there was nothing to close.
	Escape() bool
	// View returns exactly height lines of exactly width cells.
	View(width, height int, focused bool) []string
	// MoveLines moves the cursor by screen rows.
	MoveLines(delta int)
	// Click puts the cursor at a cell of the last view.
	Click(x, y int, extend bool)
	// HasSelection reports whether text is selected.
	HasSelection() bool
	// ToggleCheckbox flips the checklist item at the cursor, if there is one.
	ToggleCheckbox() bool
	// LinkAtCursor returns the title of the [[link]] at the cursor.
	LinkAtCursor() (string, bool)
	// SetTitles supplies the names offered after typing [[.
	SetTitles(titles []string)
	SetStyles(st styles.Styles)
	SetVim(on bool)
	// Progress is how far down the text the cursor is, from 0 to 1.
	Progress() float64
	// Status describes the cursor position and mode.
	Status() string
}

// Clipboard is the system clipboard.
type Clipboard interface {
	Read() (string, error)
	Write(string) error
}

// Model implements Editor.
type Model struct {
	buf    buffer
	styles styles.Styles
	clip   Clipboard
	yank   string // last copied text, in case the clipboard is unavailable

	top    struct{ line, row int } // first visible row
	width  int                     // text width of the last view
	gutter int
	height int

	titles   []string
	complete completion
	find     find
	vim      vim
}

var _ Editor = (*Model)(nil)

// New returns an empty editor.
func New(clip Clipboard) *Model {
	return &Model{buf: newBuffer(""), clip: clip, width: 80, height: 20, find: newFind()}
}

func (m *Model) SetValue(text string) {
	version := m.buf.version
	m.buf = newBuffer(text)
	m.buf.version = version + 1
	m.top.line, m.top.row = 0, 0
	m.complete = completion{}
	m.find.open = false
	m.vim.reset()
}

func (m *Model) Value() string              { return m.buf.text() }
func (m *Model) Version() int               { return m.buf.version }
func (m *Model) SetTitles(titles []string)  { m.titles = titles }
func (m *Model) SetStyles(st styles.Styles) { m.styles = st }
func (m *Model) HasSelection() bool         { _, _, ok := m.buf.selection(); return ok }

func (m *Model) SetVim(on bool) {
	m.vim.on = on
	m.vim.reset()
}

func (m *Model) LinkAtCursor() (string, bool) { return note.LinkAt(m.buf.line(), m.buf.cur.col) }

func (m *Model) ToggleCheckbox() bool {
	line, ok := note.ToggleCheckbox(m.buf.line())
	if ok {
		cur := m.buf.cur
		m.buf.replace(pos{cur.line, 0}, pos{cur.line, len(m.buf.line())}, line, editOther)
		m.buf.cur = cur
	}
	return ok
}

// makeCheckbox flips the checklist item at the cursor, or turns any other line
// into one.
func (m *Model) makeCheckbox() {
	if m.ToggleCheckbox() || m.inCode(m.buf.cur.line) {
		return
	}
	cur, line := m.buf.cur, m.buf.line()
	at, add := len(line)-len(strings.TrimLeft(line, " \t")), "- [ ] "
	if g := itemStart.FindStringSubmatchIndex(line); g != nil && g[10] >= 0 { // already a list item
		at, add = g[1], "[ ] "
	}
	m.buf.replace(pos{cur.line, at}, pos{cur.line, at}, add, editOther)
	if cur.col >= at {
		cur.col += len(add)
	}
	m.buf.cur = cur
}

func (m *Model) inCode(line int) bool { return codeLines(m.buf.lines, line, line+1)[0] }

func (m *Model) MoveLines(delta int) {
	goal := m.buf.goal
	p := m.buf.vertical(delta, m.width)
	if goal < 0 {
		goal = m.buf.goal
	}
	m.buf.moveTo(p, false)
	m.buf.goal = goal
}

func (m *Model) Progress() float64 {
	return float64(m.buf.cur.line) / float64(max(1, len(m.buf.lines)-1))
}

func (m *Model) Status() string {
	s := fmt.Sprintf("Ln %d, Col %d", m.buf.cur.line+1, widthOf(m.buf.line()[:m.buf.cur.col])+1)
	if m.vim.on {
		s = m.vim.name() + "  " + s
	}
	return s
}

func (m *Model) Escape() bool {
	switch {
	case m.complete.open:
		m.complete.open = false
	case m.find.open:
		m.find.open = false
		if from, _, ok := m.buf.selection(); ok && m.vim.on {
			m.buf.moveTo(from, false) // rest on the match
		}
	case m.vim.on && m.vim.escape(m):
	case m.HasSelection():
		m.buf.anchor = nil
	default:
		return false
	}
	return true
}

func (m *Model) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		if m.find.open {
			return m.find.update(m, msg)
		}
		m.buf.insert(note.CleanContent(msg.Content), editOther)
		m.complete.open = false
	case tea.KeyPressMsg:
		if m.find.open {
			return m.find.update(m, msg)
		}
		if m.complete.open && m.complete.key(m, msg.String()) {
			return nil
		}
		if !m.vim.on || !m.vim.key(m, msg) {
			m.key(msg)
		}
		m.complete.refresh(m)
	}
	return nil
}

// key handles ordinary, modeless editing.
func (m *Model) key(msg tea.KeyPressMsg) {
	b := &m.buf
	k := msg.String()
	bare := strings.Replace(k, "shift+", "", 1)
	extend := bare != k
	if to, ok := m.motion(bare); ok {
		if bare == "left" || bare == "right" {
			if from, end, sel := b.selection(); sel && !extend { // collapse to that side
				to = end
				if bare == "left" {
					to = from
				}
			}
		}
		goal := b.goal
		b.moveTo(to, extend)
		if bare == "up" || bare == "down" || bare == "pgup" || bare == "pgdown" {
			b.goal = goal
		}
		return
	}
	switch k {
	case "enter":
		m.newline()
	case "tab":
		m.indent(1)
	case "shift+tab":
		m.indent(-1)
	case "backspace", "shift+backspace":
		m.erase(b.left(b.cur), editErase)
	case "delete":
		m.erase(b.right(b.cur), editErase)
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		m.erase(b.wordLeft(b.cur), editOther)
	case "alt+d", "alt+delete", "ctrl+delete":
		m.erase(b.wordRight(b.cur), editOther)
	case "ctrl+u":
		m.erase(pos{b.cur.line, 0}, editOther)
	case "ctrl+k":
		if m.HasSelection() || b.cur.col < len(b.line()) {
			m.erase(pos{b.cur.line, len(b.line())}, editOther)
		} else {
			m.erase(b.right(b.cur), editOther)
		}
	case "ctrl+z":
		b.undoEdit()
	case "ctrl+y", "ctrl+shift+z":
		b.redoEdit()
	case "ctrl+a":
		b.moveTo(pos{}, false)
		b.moveTo(b.end(), true)
	case "ctrl+c":
		m.copySelection()
	case "ctrl+x":
		if m.copySelection() {
			b.insert("", editOther)
		}
	case "ctrl+v":
		b.insert(note.CleanContent(m.clipboard()), editOther)
	case "ctrl+t":
		m.makeCheckbox()
	case "ctrl+b":
		m.surround("**")
	case "alt+i":
		m.surround("*")
	case "ctrl+f":
		m.find.show(m, false)
	case "ctrl+r":
		m.find.show(m, true)
	default:
		if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
			kind := editType
			if msg.Text == " " { // undo one word at a time
				b.last = editOther
			}
			b.insert(note.CleanContent(msg.Text), kind)
		}
	}
}

// motion maps a movement key to its destination.
func (m *Model) motion(k string) (pos, bool) {
	b := &m.buf
	rows := wrap(b.line(), m.width)
	r := rows[rowOf(rows, b.cur.col)]
	switch k {
	case "left":
		return b.left(b.cur), true
	case "right":
		return b.right(b.cur), true
	case "up":
		return b.vertical(-1, m.width), true
	case "down":
		return b.vertical(1, m.width), true
	case "pgup":
		return b.vertical(1-m.height, m.width), true
	case "pgdown":
		return b.vertical(m.height-1, m.width), true
	case "home":
		return pos{b.cur.line, r.start}, true
	case "end":
		if r.end < len(b.line()) { // the last place that is still on this row
			return b.left(pos{b.cur.line, r.end}), true
		}
		return pos{b.cur.line, r.end}, true
	case "ctrl+home":
		return pos{}, true
	case "ctrl+end":
		return b.end(), true
	case "ctrl+left", "alt+left", "alt+b":
		return b.wordLeft(b.cur), true
	case "ctrl+right", "alt+right", "alt+f":
		return b.wordRight(b.cur), true
	}
	return pos{}, false
}

// erase deletes the selection, or else the text between the cursor and to.
func (m *Model) erase(to pos, k editKind) {
	if m.HasSelection() {
		m.buf.insert("", editOther)
		return
	}
	m.buf.replace(m.buf.cur, to, "", k)
}

func (m *Model) copySelection() bool {
	from, to, ok := m.buf.selection()
	if ok {
		m.copy(m.buf.slice(from, to))
	}
	return ok
}

func (m *Model) copy(text string) {
	m.yank = text
	_ = m.clip.Write(text) // yank still works without a system clipboard
}

func (m *Model) clipboard() string {
	if s, err := m.clip.Read(); err == nil && s != "" {
		return s
	}
	return m.yank
}

func (m *Model) surround(mark string) {
	b := &m.buf
	from, to, ok := b.selection()
	if !ok {
		b.insert(mark+mark, editOther)
		b.cur.col -= len(mark)
		return
	}
	b.replace(from, to, mark+b.slice(from, to)+mark, editOther)
}

var itemStart = regexp.MustCompile(`^(\s*)(?:([-*+])|(\d{1,9})([.)]))(\s+)(\[[ xX]\]\s+)?|^\s*>\s?`)

// newline continues lists, checklists and quotes; on an empty item it ends the
// list instead.
func (m *Model) newline() {
	b := &m.buf
	line := b.line()
	g := itemStart.FindStringSubmatchIndex(line)
	if g == nil || b.cur.col < g[1] || m.HasSelection() || codeLines(b.lines, b.cur.line, b.cur.line+1)[0] {
		b.insert("\n", editOther)
		return
	}
	if strings.TrimSpace(line[g[1]:]) == "" {
		b.replace(pos{b.cur.line, 0}, pos{b.cur.line, len(line)}, "", editOther)
		return
	}
	next := line[:g[1]]
	if g[6] >= 0 { // a numbered item
		n, _ := strconv.Atoi(line[g[6]:g[7]])
		next = line[:g[6]] + strconv.Itoa(n+1) + line[g[7]:g[1]]
	}
	if g[12] >= 0 {
		next = strings.NewReplacer("[x]", "[ ]", "[X]", "[ ]").Replace(next)
	}
	b.insert("\n"+next, editOther)
}

// indent shifts the selected lines, or a list item. Elsewhere Tab inserts
// spaces at the cursor.
func (m *Model) indent(dir int) {
	const step = "  "
	b := &m.buf
	from, to, selected := b.selection()
	if !selected {
		from, to = b.cur, b.cur
		if dir > 0 && !itemStart.MatchString(b.line()) {
			b.insert(step, editOther)
			return
		}
	}
	lines := slices.Clone(b.lines[from.line : to.line+1])
	shift := 0
	for i, l := range lines {
		if dir > 0 {
			lines[i] = step + l
		} else {
			lines[i] = strings.TrimPrefix(strings.TrimPrefix(l, " "), " ")
		}
		shift = len(lines[i]) - len(l) // ends as the cursor line's when nothing is selected
	}
	cur := b.cur
	b.replace(pos{from.line, 0}, pos{to.line, len(b.lines[to.line])}, strings.Join(lines, "\n"), editOther)
	if selected {
		b.anchor = &pos{from.line, 0}
	} else {
		b.cur = pos{cur.line, max(0, cur.col+shift)}
	}
}

func (m *Model) Click(x, y int, extend bool) {
	if m.find.open && y >= m.height {
		return
	}
	line, r := m.top.line, m.top.row
	rows := wrap(m.buf.lines[line], m.width)
	for ; y > 0; y-- {
		if r++; r < len(rows) {
			continue
		}
		if line == len(m.buf.lines)-1 {
			m.buf.moveTo(m.buf.end(), extend)
			return
		}
		line, r = line+1, 0
		rows = wrap(m.buf.lines[line], m.width)
	}
	text := m.buf.lines[line]
	col := colAt(text, rows[r], max(0, x-m.gutter))
	if _, open, end, ok := boxAt(text); ok && !extend && x >= m.gutter && col >= open && col < end && !m.inCode(line) {
		cur := m.buf.cur
		m.buf.cur = pos{line, col}
		m.ToggleCheckbox()
		m.buf.cur = cur // ticking a box does not interrupt writing elsewhere
		return
	}
	m.buf.moveTo(pos{line, col}, extend)
}

// scroll keeps the cursor in view.
func (m *Model) scroll() {
	cur := m.buf.cur
	m.top.line = min(m.top.line, len(m.buf.lines)-1)
	at := rowOf(wrap(m.buf.line(), m.width), cur.col)
	if cur.line < m.top.line || cur.line == m.top.line && at < m.top.row {
		m.top.line, m.top.row = cur.line, at
		return
	}
	// Walk up from the cursor; if the top is not met, it is too far away.
	line, r := cur.line, at
	for n := m.height - 1; n > 0; n-- {
		if line == m.top.line && r <= m.top.row || line < m.top.line {
			return
		}
		if r--; r < 0 {
			if line == 0 {
				m.top.line, m.top.row = 0, 0
				return
			}
			line--
			r = len(wrap(m.buf.lines[line], m.width)) - 1
		}
	}
	if m.top.line < line || m.top.line == line && m.top.row < r {
		m.top.line, m.top.row = line, r
	}
}

func (m *Model) View(width, height int, focused bool) []string {
	m.gutter = max(3, len(strconv.Itoa(len(m.buf.lines)))) + 1
	m.width = max(2, width-m.gutter-1) // one spare cell for the cursor
	m.height = height
	var bar []string
	if m.find.open {
		bar = m.find.view(m.styles, width)
		m.height = max(1, height-len(bar))
	}
	m.scroll()

	var out []string
	line, r := m.top.line, m.top.row
	last := min(len(m.buf.lines), line+m.height)
	inCode := codeLines(m.buf.lines, line, last)
	cursorRow, cursorX := -1, 0
	for ; line < last && len(out) < m.height; line, r = line+1, 0 {
		text := m.buf.lines[line]
		rows := wrap(text, m.width)
		paint := m.painter(line, inCode[line-m.top.line], focused)
		current := rowOf(rows, m.buf.cur.col)
		for ; r < len(rows) && len(out) < m.height; r++ {
			number := ""
			if r == 0 {
				number = strconv.Itoa(line + 1)
			}
			style := m.styles.Faint
			if line == m.buf.cur.line {
				style = m.styles.Muted
				if r == current {
					cursorRow, cursorX = len(out), widthOf(text[rows[r].start:m.buf.cur.col])
				}
			}
			out = append(out, components.Fit(style.Render(fmt.Sprintf("%*s ", m.gutter-1, number))+paint(rows[r], r == len(rows)-1), width))
		}
	}
	for len(out) < m.height {
		out = append(out, strings.Repeat(" ", width))
	}
	if focused && m.complete.open && cursorRow >= 0 {
		out = m.complete.draw(m.styles, out, m.gutter+cursorX, cursorRow, width)
	}
	return append(out, bar...)[:height]
}

// painter returns a function that draws rows of one line.
func (m *Model) painter(line int, inCode, focused bool) func(r row, lastRow bool) string {
	text := m.buf.lines[line]
	spans := highlight(m.styles, text, inCode)
	if m.find.open {
		for _, hit := range m.find.inLine(text) {
			spans = append(spans, span{hit[0], hit[1], m.styles.Strong.Background(m.styles.Selection).Underline(true)})
		}
	}
	var boxes map[int]string
	if !inCode {
		boxes = drawBox(text)
		// Show the Markdown itself while the cursor is inside it.
		if marker, _, end, ok := boxAt(text); ok && focused && m.buf.cur.line == line && m.buf.cur.col >= marker && m.buf.cur.col < end {
			boxes = nil
		}
	}
	from, to, selected := m.buf.selection()
	styleAt := make([]int, len(text)+1) // index into spans
	for i, s := range spans {
		for j := s.start; j < s.end; j++ {
			styleAt[j] = i
		}
	}
	return func(r row, lastRow bool) string {
		var b, run strings.Builder
		runStyle := lipgloss.Style{}
		runKey := -1
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(runStyle.Render(run.String()))
				run.Reset()
			}
		}
		for i := r.start; i < r.end; {
			n, w := cluster(text[i:])
			here := pos{line, i}
			inSelection := selected && !here.before(from) && here.before(to)
			atCursor := focused && here == m.buf.cur && !m.find.open
			key := styleAt[i]*4 + b2i(inSelection)*2 + b2i(atCursor)
			if key != runKey {
				flush()
				runKey, runStyle = key, spans[styleAt[i]].style
				if inSelection {
					runStyle = runStyle.Background(m.styles.Selection)
				}
				if atCursor {
					runStyle = runStyle.Reverse(true)
				}
			}
			if box, ok := boxes[i]; ok {
				run.WriteString(box)
			} else if text[i] == '\t' {
				run.WriteString(strings.Repeat(" ", w))
			} else {
				run.WriteString(text[i : i+n])
			}
			i += n
		}
		flush()
		if focused && lastRow && m.buf.cur == (pos{line, len(text)}) && !m.find.open {
			b.WriteString(m.styles.Text.Reverse(true).Render(" "))
		}
		return b.String()
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
