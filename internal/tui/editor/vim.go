package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type vimMode int

const (
	normal vimMode = iota
	insert
	visual
	visualLine
)

// vim adds modal editing: the common motions, operators d, c and y with counts,
// visual selection, and u, ctrl+r, p, /, n and N.
type vim struct {
	on       bool
	mode     vimMode
	count    int
	operator string // d, c or y, waiting for a motion
	prefix   string // g, waiting for a second g
	lineYank bool   // the last yank was of whole lines
}

func (v *vim) reset() { *v = vim{on: v.on} }

func (v *vim) name() string {
	return [...]string{"NORMAL", "INSERT", "VISUAL", "V-LINE"}[v.mode]
}

// escape returns to normal mode; false means it was already there.
func (v *vim) escape(m *Model) bool {
	idle := v.mode == normal && v.operator == "" && v.count == 0 && v.prefix == ""
	if v.mode == insert && m.buf.cur.col > 0 {
		m.buf.cur = m.buf.left(m.buf.cur)
	}
	v.reset()
	m.buf.anchor, m.buf.last = nil, editOther
	return !idle
}

// key handles a key; false passes it to the ordinary editing keys, which
// covers insert mode, arrows and control keys.
func (v *vim) key(m *Model, msg tea.KeyPressMsg) bool {
	if v.mode == insert {
		return false
	}
	k := msg.String()
	switch k {
	case "ctrl+r":
		m.buf.redoEdit()
		return true
	case "enter", "backspace", "tab", "delete", "space":
		alias := map[string]string{"enter": "j", "backspace": "h", "space": "l", "delete": "x"}[k]
		if alias == "" {
			return true
		}
		k = alias
	}
	if msg.Text == "" && k == msg.String() {
		return false // arrows, ctrl+f and so on
	}
	if len(k) == 1 && (k[0] >= '1' && k[0] <= '9' || k == "0" && v.count > 0) {
		v.count = min(v.count*10+int(k[0]-'0'), 9999)
		return true
	}
	if k == "g" && v.prefix == "" {
		v.prefix = "g"
		return true
	}
	if v.prefix == "g" {
		k = "g" + k
		v.prefix = ""
	}
	count := max(1, v.count)
	explicit := v.count > 0
	b := &m.buf

	if v.mode == visual || v.mode == visualLine {
		if v.visualKey(m, k) {
			return true
		}
	} else if v.operator != "" && k == v.operator { // dd, cc, yy
		v.lines(m, v.operator, b.cur.line, min(b.cur.line+count, len(b.lines))-1)
		return true
	}

	if to, linewise, ok := v.motion(m, k, count, explicit); ok {
		switch {
		case v.operator != "" && linewise:
			first, last := ordered(b.cur, to)
			v.lines(m, v.operator, first.line, last.line)
		case v.operator != "":
			op := v.operator
			if op == "c" && k == "w" { // cw keeps the space after the word
				to = b.cur
				for range count {
					to = v.wordEnd(b, to)
				}
			}
			from, end := ordered(b.cur, to)
			v.apply(m, op, from, end)
		default:
			goal := b.goal
			b.moveTo(to, v.mode != normal)
			if k == "j" || k == "k" {
				b.goal = goal
			}
			v.clamp(m)
		}
		v.count, v.operator = 0, ""
		return true
	}
	v.command(m, k, count)
	return true
}

func (v *vim) wordEnd(b *buffer, p pos) pos {
	p = b.right(p)
	for p != b.end() && !b.atWord(p) {
		p = b.right(p)
	}
	for b.atWord(p) {
		p = b.right(p)
	}
	return p
}

func (v *vim) motion(m *Model, k string, count int, explicit bool) (to pos, linewise, ok bool) {
	b := &m.buf
	to = b.cur
	repeat := func(f func(pos) pos) {
		for range count {
			to = f(to)
		}
	}
	line := b.line()
	switch k {
	case "h":
		repeat(func(p pos) pos {
			if p.col == 0 {
				return p
			}
			return b.left(p)
		})
	case "l":
		repeat(func(p pos) pos {
			if p.col >= len(line) {
				return p
			}
			return b.right(p)
		})
	case "j":
		if v.operator != "" {
			return pos{min(to.line+count, len(b.lines)-1), 0}, true, true
		}
		to = b.vertical(count, m.width)
	case "k":
		if v.operator != "" {
			return pos{max(to.line-count, 0), 0}, true, true
		}
		to = b.vertical(-count, m.width)
	case "w":
		repeat(b.wordRight)
	case "b":
		repeat(b.wordLeft)
	case "e":
		repeat(func(p pos) pos { return v.wordEnd(b, p) })
		if v.operator == "" {
			to = b.left(to)
			if to == b.cur { // already at the end of a word
				to = b.left(v.wordEnd(b, b.right(to)))
			}
		}
	case "0":
		to.col = 0
	case "^":
		to.col = len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
	case "$":
		to.col = len(line)
	case "gg":
		if !explicit {
			count = 1
		}
		to = pos{min(count, len(b.lines)) - 1, 0}
		linewise = true
	case "G":
		if !explicit {
			count = len(b.lines)
		}
		to = pos{min(count, len(b.lines)) - 1, 0}
		linewise = true
	default:
		return to, false, false
	}
	return to, linewise, true
}

// apply runs an operator on a range of characters.
func (v *vim) apply(m *Model, op string, from, to pos) {
	m.copy(m.buf.slice(from, to))
	v.lineYank = false
	if op == "y" {
		m.buf.moveTo(from, false)
	} else {
		m.buf.replace(from, to, "", editOther)
	}
	v.mode, v.operator, v.count = normal, "", 0
	if op == "c" {
		v.mode = insert
	}
	v.clamp(m)
}

// lines runs an operator on whole lines.
func (v *vim) lines(m *Model, op string, first, last int) {
	b := &m.buf
	m.copy(strings.Join(b.lines[first:last+1], "\n") + "\n")
	v.lineYank = true
	v.mode, v.operator, v.count = normal, "", 0
	switch op {
	case "y":
		b.anchor = nil
	case "c":
		b.replace(pos{first, 0}, pos{last, len(b.lines[last])}, "", editOther)
		v.mode = insert
	case "d":
		from, to := pos{first, 0}, pos{last + 1, 0}
		if last == len(b.lines)-1 { // also remove the line break before
			to = b.end()
			if first > 0 {
				from = pos{first - 1, len(b.lines[first-1])}
			}
		}
		b.replace(from, to, "", editOther)
		b.cur = pos{min(first, len(b.lines)-1), 0}
	}
	v.clamp(m)
}

func (v *vim) visualKey(m *Model, k string) bool {
	b := &m.buf
	switch k {
	case "d", "x", "y", "c":
		if k == "x" {
			k = "d"
		}
		anchor := b.cur
		if b.anchor != nil {
			anchor = *b.anchor
		}
		from, to := ordered(anchor, b.cur)
		if v.mode == visualLine {
			v.lines(m, k, from.line, to.line)
			b.cur = pos{min(from.line, len(b.lines)-1), 0}
		} else {
			v.apply(m, k, from, b.right(to)) // the character under the cursor counts
		}
	case "v", "V":
		v.escape(m)
	default:
		return false
	}
	return true
}

func (v *vim) command(m *Model, k string, count int) {
	b := &m.buf
	line := b.line()
	v.count = 0
	if v.operator != "" { // an unknown motion cancels the operator
		v.operator = ""
		return
	}
	switch k {
	case "d", "c", "y":
		v.operator, v.count = k, 0
		if count > 1 {
			v.count = count
		}
	case "i":
		v.mode = insert
	case "a":
		if b.cur.col < len(line) {
			b.moveTo(b.right(b.cur), false)
		}
		v.mode = insert
	case "I":
		b.moveTo(pos{b.cur.line, len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))}, false)
		v.mode = insert
	case "A":
		b.moveTo(pos{b.cur.line, len(line)}, false)
		v.mode = insert
	case "o":
		b.moveTo(pos{b.cur.line, len(line)}, false)
		m.newline()
		v.mode = insert
	case "O":
		b.replace(pos{b.cur.line, 0}, pos{b.cur.line, 0}, "\n", editOther)
		b.cur = pos{b.cur.line - 1, 0}
		v.mode = insert
	case "x":
		to := b.cur
		for i := 0; i < count && to.col < len(line); i++ {
			to = b.right(to)
		}
		if to != b.cur {
			v.apply(m, "d", b.cur, to)
		}
	case "D", "C":
		v.apply(m, strings.ToLower(k), b.cur, pos{b.cur.line, len(line)})
	case "p", "P":
		v.paste(m, k == "p", count)
	case "u":
		b.undoEdit()
	case "v":
		v.mode = visual
		b.anchor = &pos{b.cur.line, b.cur.col}
	case "V":
		v.mode = visualLine
		b.anchor = &pos{b.cur.line, 0}
		b.cur.col = len(line)
	case "/":
		m.find.show(m, false)
	case "n", "N":
		found := false
		if k == "n" {
			found = m.find.seek(m, b.right(b.cur), 1)
		} else {
			found = m.find.seek(m, b.cur, -1)
		}
		if from, _, ok := b.selection(); found && ok {
			b.moveTo(from, false)
		}
	}
	v.clamp(m)
}

func (v *vim) paste(m *Model, after bool, count int) {
	b := &m.buf
	text := strings.Repeat(m.clipboard(), count)
	if v.lineYank && strings.HasSuffix(text, "\n") {
		at, line := pos{b.cur.line, 0}, b.cur.line
		if after {
			at, line = pos{b.cur.line, len(b.line())}, b.cur.line+1
			text = "\n" + strings.TrimSuffix(text, "\n")
		}
		b.replace(at, at, text, editOther)
		b.cur = pos{line, 0}
		return
	}
	if after && b.cur.col < len(b.line()) {
		b.cur = b.right(b.cur)
	}
	b.replace(b.cur, b.cur, text, editOther)
	b.cur = b.left(b.cur)
}

// clamp keeps the normal-mode cursor on a character rather than after the last.
func (v *vim) clamp(m *Model) {
	b := &m.buf
	if v.mode == normal && b.cur.col > 0 && b.cur.col >= len(b.line()) {
		b.cur = b.left(b.cur)
	}
}
