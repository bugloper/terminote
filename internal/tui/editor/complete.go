package editor

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

const maxChoices = 6

// completion offers note titles while a [[link is being typed.
type completion struct {
	open     bool
	start    int // byte offset just after [[
	choices  []string
	selected int
	seen     int // buffer version last examined
}

// refresh opens, updates or closes the list after an edit.
func (c *completion) refresh(m *Model) {
	if c.seen == m.buf.version {
		c.open = false // the cursor moved without typing
		return
	}
	c.seen, c.open = m.buf.version, false
	before := m.buf.line()[:m.buf.cur.col]
	i := strings.LastIndex(before, "[[")
	if i < 0 || strings.ContainsAny(before[i+2:], "[]|#") {
		return
	}
	c.start = i + 2
	c.choices = search.Rank(before[i+2:], m.titles, func(s string) string { return s })
	c.choices = c.choices[:min(maxChoices, len(c.choices))]
	c.selected, c.open = 0, len(c.choices) > 0
}

// key handles a key press while the list is open; false passes it on.
func (c *completion) key(m *Model, k string) bool {
	switch k {
	case "up":
		c.selected = (c.selected + len(c.choices) - 1) % len(c.choices)
	case "down":
		c.selected = (c.selected + 1) % len(c.choices)
	case "enter", "tab":
		b := &m.buf
		to := b.cur
		if strings.HasPrefix(b.line()[to.col:], "]]") {
			to.col += 2
		}
		b.replace(pos{to.line, c.start}, to, c.choices[c.selected]+"]]", editOther)
		c.open, c.seen = false, b.version
	default:
		return false
	}
	return true
}

// draw lays the list over the text, below the cursor or above it if there is
// no room.
func (c *completion) draw(st styles.Styles, lines []string, x, y, width int) []string {
	w := 0
	for _, s := range c.choices {
		w = max(w, lipgloss.Width(s)+3)
	}
	w = min(w, width)
	var box []string
	for i, s := range c.choices {
		box = append(box, components.Row(st, []components.Segment{{Text: s, Style: st.Text.Background(st.Selection)}},
			nil, w, i == c.selected, true))
	}
	top := y + 1
	if top+len(box) > len(lines) {
		top = max(0, y-len(box))
	}
	out := lipgloss.NewCompositor(
		lipgloss.NewLayer(strings.Join(lines, "\n")),
		lipgloss.NewLayer(strings.Join(box, "\n")).X(max(0, min(x, width-w))).Y(top).Z(1),
	).Render()
	drawn := strings.Split(out, "\n")
	for len(drawn) < len(lines) {
		drawn = append(drawn, "")
	}
	for i := range drawn { // the compositor drops trailing blanks
		drawn[i] = components.Fit(drawn[i], width)
	}
	return drawn[:len(lines)]
}
