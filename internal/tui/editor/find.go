package editor

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// find is the find and replace bar. Matching ignores case unless the query
// contains a capital letter.
type find struct {
	open      bool
	replacing bool
	onReplace bool // the replacement field has focus
	query     textinput.Model
	with      textinput.Model
	pattern   *regexp.Regexp // nil while the query is empty
	message   string
}

func newFind() find {
	return find{query: components.NewInput(), with: components.NewInput()}
}

func (f *find) show(m *Model, replacing bool) {
	f.open, f.replacing, f.onReplace, f.message = true, replacing, false, ""
	if from, to, ok := m.buf.selection(); ok && from.line == to.line {
		f.query.SetValue(m.buf.slice(from, to))
		f.query.CursorEnd()
		m.buf.moveTo(from, false)
	}
	f.with.Blur()
	f.query.Focus()
	f.compile()
}

func (f *find) compile() {
	f.pattern = nil
	if q := f.query.Value(); q != "" {
		expr := regexp.QuoteMeta(q)
		if q == strings.ToLower(q) {
			expr = "(?i)" + expr
		}
		f.pattern = regexp.MustCompile(expr)
	}
}

func (f *find) inLine(line string) [][]int {
	if f.pattern == nil {
		return nil
	}
	return f.pattern.FindAllStringIndex(line, -1)
}

func (f *find) update(m *Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		f.message = ""
		switch k.String() {
		case "enter":
			if f.onReplace {
				f.replaceOne(m)
			} else {
				f.next(m, 1)
			}
			return nil
		case "down":
			f.next(m, 1)
			return nil
		case "up":
			f.next(m, -1)
			return nil
		case "tab", "shift+tab":
			if f.replacing {
				f.onReplace = !f.onReplace
				f.query.Blur()
				f.with.Blur()
				if f.onReplace {
					return f.with.Focus()
				}
				return f.query.Focus()
			}
			return nil
		case "ctrl+r":
			f.replacing = true
			return nil
		case "ctrl+a":
			if f.replacing {
				f.replaceAll(m)
				return nil
			}
		}
	}
	var cmd tea.Cmd
	if f.onReplace {
		f.with, cmd = f.with.Update(msg)
		return cmd
	}
	before := f.query.Value()
	f.query, cmd = f.query.Update(msg)
	if f.query.Value() != before {
		f.compile()
		if from, _, ok := m.buf.selection(); ok { // keep refining the same match
			m.buf.moveTo(from, false)
		}
		f.seek(m, m.buf.cur, 1)
	}
	return cmd
}

// next selects the match after (or before) the current one, wrapping around.
func (f *find) next(m *Model, dir int) {
	from := m.buf.cur
	if a, b, ok := m.buf.selection(); ok {
		from = b
		if dir < 0 {
			from = a
		}
	}
	f.seek(m, from, dir)
}

func (f *find) seek(m *Model, from pos, dir int) bool {
	if f.pattern == nil {
		return false
	}
	n := len(m.buf.lines)
	for i := 0; i <= n; i++ { // the starting line is visited twice, for both parts
		line := ((from.line+i*dir)%n + n) % n
		hits := f.inLine(m.buf.lines[line])
		for j := range hits {
			hit := hits[j]
			if dir < 0 {
				hit = hits[len(hits)-1-j]
			}
			if i == 0 && (dir > 0 && hit[0] < from.col || dir < 0 && hit[1] > from.col) {
				continue
			}
			m.buf.moveTo(pos{line, hit[0]}, false)
			m.buf.moveTo(pos{line, hit[1]}, true)
			return true
		}
	}
	f.message = "No matches"
	return false
}

func (f *find) replaceOne(m *Model) {
	from, to, ok := m.buf.selection()
	if ok && from.line == to.line && f.pattern != nil {
		if at := f.pattern.FindStringIndex(m.buf.slice(from, to)); at != nil && at[0] == 0 && at[1] == to.col-from.col {
			m.buf.replace(from, to, f.with.Value(), editOther)
		}
	}
	f.next(m, 1)
}

func (f *find) replaceAll(m *Model) {
	if f.pattern == nil {
		return
	}
	text := m.buf.text()
	n := len(f.pattern.FindAllStringIndex(text, -1))
	if n > 0 {
		cur := m.buf.cur
		m.buf.replace(pos{}, m.buf.end(), f.pattern.ReplaceAllLiteralString(text, f.with.Value()), editOther)
		m.buf.cur = pos{min(cur.line, len(m.buf.lines)-1), 0}
	}
	f.message = fmt.Sprintf("Replaced %d", n)
}

func (f *find) view(st styles.Styles, width int) []string {
	field := func(label string, in textinput.Model, focused bool, hint string) string {
		style := st.Muted
		if focused {
			style = st.Accent
		}
		in = components.StyleInput(in, st, max(4, min(30, width-len(label)-3)))
		return components.Fit(style.Render(label)+" "+components.Fit(in.View(), in.Width()+1)+" "+st.Muted.Render(hint), width)
	}
	hint := "enter next  ↑ previous  esc close"
	if f.message != "" {
		hint = f.message
	}
	out := []string{st.Faint.Render(strings.Repeat("─", width)), field("Find   ", f.query, !f.onReplace, hint)}
	if f.replacing {
		out = append(out, field("Replace", f.with, f.onReplace, "enter replace  ctrl+a all  tab switch"))
	}
	return out
}
