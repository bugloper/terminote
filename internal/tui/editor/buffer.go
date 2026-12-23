package editor

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const (
	tabWidth = 4
	maxUndo  = 500
)

// pos is a place in the text: a line and a byte offset, which always sits on a
// grapheme boundary so that one key press never splits a visible character.
type pos struct{ line, col int }

func (p pos) before(o pos) bool { return p.line < o.line || p.line == o.line && p.col < o.col }

func ordered(a, b pos) (pos, pos) {
	if b.before(a) {
		return b, a
	}
	return a, b
}

// editKind groups consecutive edits of one kind into a single undo step.
type editKind int

const (
	editOther editKind = iota // never grouped
	editType
	editErase
)

type state struct {
	lines []string
	cur   pos
}

// buffer is the text, its cursor and selection, and the undo history.
type buffer struct {
	lines   []string
	cur     pos
	anchor  *pos // the other end of the selection
	goal    int  // column wanted by vertical movement, or -1
	version int  // increases with every change to the text

	undo, redo []state
	last       editKind
}

func newBuffer(text string) buffer {
	return buffer{lines: strings.Split(text, "\n"), goal: -1}
}

func (b *buffer) text() string { return strings.Join(b.lines, "\n") }
func (b *buffer) line() string { return b.lines[b.cur.line] }
func (b *buffer) end() pos {
	n := len(b.lines) - 1
	return pos{n, len(b.lines[n])}
}

// checkpoint records the state before an edit, unless the edit continues the
// previous one.
func (b *buffer) checkpoint(k editKind) {
	b.redo = nil
	if k != editOther && k == b.last && len(b.undo) > 0 {
		return
	}
	b.last = k
	b.undo = append(b.undo, state{slices.Clone(b.lines), b.cur})
	if len(b.undo) > maxUndo {
		b.undo = slices.Delete(b.undo, 0, 1)
	}
}

func (b *buffer) travel(from, to *[]state) {
	n := len(*from)
	if n == 0 {
		return
	}
	*to = append(*to, state{slices.Clone(b.lines), b.cur})
	s := (*from)[n-1]
	*from = (*from)[:n-1]
	b.lines, b.cur, b.anchor, b.goal, b.last = s.lines, s.cur, nil, -1, editOther
	b.version++
}

func (b *buffer) undoEdit() { b.travel(&b.undo, &b.redo) }
func (b *buffer) redoEdit() { b.travel(&b.redo, &b.undo) }

// replace swaps the text between two positions and puts the cursor after the
// new text. Every edit goes through here.
func (b *buffer) replace(from, to pos, text string, k editKind) {
	from, to = ordered(from, to)
	if from == to && text == "" {
		return
	}
	b.checkpoint(k)
	head, tail := b.lines[from.line][:from.col], b.lines[to.line][to.col:]
	fresh := strings.Split(head+text+tail, "\n")
	b.lines = slices.Replace(b.lines, from.line, to.line+1, fresh...)
	last := from.line + len(fresh) - 1
	b.cur = pos{last, len(b.lines[last]) - len(tail)}
	b.anchor, b.goal = nil, -1
	b.version++
}

func (b *buffer) selection() (from, to pos, ok bool) {
	if b.anchor == nil || *b.anchor == b.cur {
		return pos{}, pos{}, false
	}
	from, to = ordered(*b.anchor, b.cur)
	return from, to, true
}

func (b *buffer) slice(from, to pos) string {
	if from.line == to.line {
		return b.lines[from.line][from.col:to.col]
	}
	parts := []string{b.lines[from.line][from.col:]}
	parts = append(parts, b.lines[from.line+1:to.line]...)
	return strings.Join(append(parts, b.lines[to.line][:to.col]), "\n")
}

func (b *buffer) insert(text string, k editKind) {
	from, to, ok := b.selection()
	if !ok {
		from, to = b.cur, b.cur
	}
	b.replace(from, to, text, k)
}

// moveTo places the cursor, extending the selection if asked.
func (b *buffer) moveTo(p pos, extend bool) {
	if extend && b.anchor == nil {
		a := b.cur
		b.anchor = &a
	} else if !extend {
		b.anchor = nil
	}
	b.cur, b.goal, b.last = p, -1, editOther
}

// cluster returns the length and width of the visible character at s[0].
func cluster(s string) (size, width int) {
	if s == "" {
		return 0, 0
	}
	if s[0] == '\t' {
		return 1, tabWidth
	}
	if s[0] < utf8.RuneSelf && (len(s) == 1 || s[1] < utf8.RuneSelf) {
		return 1, 1 // plain ASCII, the common case
	}
	c, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	return len(c), w
}

func (b *buffer) right(p pos) pos {
	if l := b.lines[p.line]; p.col < len(l) {
		n, _ := cluster(l[p.col:])
		return pos{p.line, p.col + n}
	}
	if p.line < len(b.lines)-1 {
		return pos{p.line + 1, 0}
	}
	return p
}

func (b *buffer) left(p pos) pos {
	if p.col > 0 {
		l, at := b.lines[p.line], 0
		for {
			n, _ := cluster(l[at:])
			if at+n >= p.col {
				return pos{p.line, at}
			}
			at += n
		}
	}
	if p.line > 0 {
		return pos{p.line - 1, len(b.lines[p.line-1])}
	}
	return p
}

func isWord(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

func (b *buffer) atWord(p pos) bool {
	l := b.lines[p.line]
	return p.col < len(l) && isWord(l[p.col:])
}

// wordRight returns the start of the next word.
func (b *buffer) wordRight(p pos) pos {
	for b.atWord(p) {
		p = b.right(p)
	}
	for p != b.end() && !b.atWord(p) {
		p = b.right(p)
	}
	return p
}

// wordLeft returns the start of the current or previous word.
func (b *buffer) wordLeft(p pos) pos {
	start := pos{}
	for p != start && !b.atWord(b.left(p)) {
		p = b.left(p)
	}
	for p != start && b.atWord(b.left(p)) {
		if l := b.left(p); l.line != p.line {
			break
		}
		p = b.left(p)
	}
	return p
}

// row is one screen line of a wrapped line: the bytes [start, end).
type row struct{ start, end int }

// wrap breaks a line after spaces so that each row fits in width cells. A word
// longer than a row is split.
func wrap(line string, width int) []row {
	width = max(2, width) // a wide character needs two cells
	var rows []row
	start, used, breakAt, sinceBreak := 0, 0, -1, 0
	for i := 0; i < len(line); {
		n, w := cluster(line[i:])
		if used+w > width && i > start {
			cut := i
			if breakAt > start {
				cut = breakAt
				used = sinceBreak
			} else {
				used = 0
			}
			rows = append(rows, row{start, cut})
			start, breakAt, sinceBreak = cut, -1, 0
			if cut == i {
				used = 0
			}
		}
		used += w
		sinceBreak += w
		if line[i] == ' ' || line[i] == '\t' {
			breakAt, sinceBreak = i+n, 0
		}
		i += n
	}
	return append(rows, row{start, len(line)})
}

// rowOf finds which row holds byte offset col.
func rowOf(rows []row, col int) int {
	for i := len(rows) - 1; i > 0; i-- {
		if col >= rows[i].start {
			return i
		}
	}
	return 0
}

func widthOf(s string) (w int) {
	for s != "" {
		n, cw := cluster(s)
		w += cw
		s = s[n:]
	}
	return w
}

// colAt returns the byte offset within r closest to screen column x.
func colAt(line string, r row, x int) int {
	at, w := r.start, 0
	for at < r.end {
		n, cw := cluster(line[at:])
		if w+cw > x {
			break
		}
		// Stay on this row: its end is the start of the next one.
		if at+n == r.end && r.end < len(line) {
			break
		}
		w += cw
		at += n
	}
	return at
}

// vertical returns the position delta screen rows away, keeping the column.
func (b *buffer) vertical(delta, width int) pos {
	p := b.cur
	rows := wrap(b.lines[p.line], width)
	at := rowOf(rows, p.col)
	if b.goal < 0 {
		b.goal = widthOf(b.lines[p.line][rows[at].start:p.col])
	}
	step := 1
	if delta < 0 {
		step, delta = -1, -delta
	}
	for ; delta > 0; delta-- {
		at += step
		switch {
		case at < 0 && p.line == 0:
			return pos{}
		case at < 0:
			p.line--
			rows = wrap(b.lines[p.line], width)
			at = len(rows) - 1
		case at >= len(rows) && p.line == len(b.lines)-1:
			return b.end()
		case at >= len(rows):
			p.line++
			rows = wrap(b.lines[p.line], width)
			at = 0
		}
	}
	return pos{p.line, colAt(b.lines[p.line], rows[at], b.goal)}
}
