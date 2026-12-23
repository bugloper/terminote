// Package components holds reusable, screen-agnostic interface pieces.
package components

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bugloper/terminote/internal/tui/styles"
)

// Panel chrome: a one-cell border plus one cell of padding on each side.
const (
	FrameWidth  = 4
	FrameHeight = 2
)

// Panel draws lines inside a titled border of exactly width x height cells,
// starting at line offset. Long lines are truncated.
func Panel(st styles.Styles, title string, lines []string, offset, width, height int, focused bool) string {
	border, titleStyle := st.Faint, st.Muted
	if focused {
		border, titleStyle = st.Accent, st.Accent.Bold(true)
	}
	inner, rows := width-FrameWidth, height-FrameHeight
	title = ansi.Truncate(title, inner-1, "…")
	var b strings.Builder
	b.WriteString(border.Render("╭─ "))
	b.WriteString(titleStyle.Render(title))
	b.WriteString(border.Render(" " + strings.Repeat("─", inner-1-ansi.StringWidth(title)) + "╮"))
	side := border.Render("│")
	for i := range rows {
		line := ""
		if n := offset + i; n < len(lines) {
			line = lines[n]
		}
		b.WriteString("\n" + side + " " + Fit(line, inner) + " " + side)
	}
	b.WriteString("\n" + border.Render("╰"+strings.Repeat("─", width-2)+"╯"))
	return b.String()
}

// Fit truncates or pads s to exactly width cells.
func Fit(s string, width int) string {
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

// ScrollOffset returns the first visible line that keeps cursor in view,
// centred where possible.
func ScrollOffset(total, height, cursor int) int {
	return max(0, min(cursor-height/2, total-height))
}

// Wrap splits plain text into lines no wider than width.
func Wrap(text string, width int) []string {
	text = strings.ReplaceAll(text, "\t", "    ")
	return strings.Split(ansi.Wrap(text, max(1, width), ""), "\n")
}

// Segment is a run of text in one style.
type Segment struct {
	Text  string
	Style lipgloss.Style
}

// Row lays out a list row: left segments, then a right-aligned segment. The
// last left segment gives way first when space is short. A selected row gets a
// marker, and a highlight as well when its panel has focus.
func Row(st styles.Styles, left []Segment, right Segment, width int, selected, focused bool) string {
	marker := "  "
	if selected {
		marker = "▌ "
	}
	paint := func(s Segment) string {
		if selected && focused {
			s.Style = s.Style.Background(st.Selection)
		}
		return s.Style.Render(s.Text)
	}
	free := width - ansi.StringWidth(marker)
	if w := ansi.StringWidth(right.Text); w > 0 && w+12 <= free {
		free -= w + 1
	} else {
		right.Text = ""
	}
	out := paint(Segment{marker, st.Accent})
	for _, seg := range left {
		seg.Text = ansi.Truncate(seg.Text, free, "…")
		free -= ansi.StringWidth(seg.Text)
		out += paint(seg)
	}
	out += paint(Segment{strings.Repeat(" ", max(0, free)), st.Text})
	if right.Text != "" {
		out += paint(Segment{" ", st.Text}) + paint(right)
	}
	return out
}

// Overlay centres box over a dimmed background of width x height cells.
func Overlay(st styles.Styles, background, box string, width, height int) string {
	lines := strings.Split(ansi.Strip(background), "\n")
	for i, l := range lines {
		lines[i] = st.Faint.Render(l)
	}
	x := max(0, (width-lipgloss.Width(box))/2)
	y := max(0, (height-lipgloss.Height(box))/2)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(strings.Join(lines, "\n")),
		lipgloss.NewLayer(box).X(x).Y(y).Z(1),
	).Render()
}
