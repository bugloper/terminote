package components

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// PickItem is one row of a picker. Label and Preview may contain the match
// markers of the search package.
type PickItem struct {
	Icon, Label, Hint, Preview string
	Value                      any
}

// Picker is a modal with a query field over a list of results.
type Picker struct {
	Title   string
	Items   []PickItem // what is shown now
	Message string     // shown when Items is empty
	Preview bool       // reserve lines for the selected item's preview

	input    textinput.Model
	selected int
}

// NewPicker returns an empty picker.
func NewPicker(title, placeholder string) *Picker {
	p := &Picker{Title: title, input: NewInput()}
	p.input.Placeholder = placeholder
	p.input.Focus()
	return p
}

// Query returns what has been typed.
func (p *Picker) Query() string { return strings.TrimSpace(p.input.Value()) }

// SetQuery replaces the text in the query field.
func (p *Picker) SetQuery(s string) {
	p.input.SetValue(s)
	p.input.CursorEnd()
}

// SetItems replaces the results and selects the first.
func (p *Picker) SetItems(items []PickItem) { p.Items, p.selected = items, 0 }

// Current returns the selected item.
func (p *Picker) Current() (PickItem, bool) {
	if p.selected < len(p.Items) {
		return p.Items[p.selected], true
	}
	return PickItem{}, false
}

// Update moves the selection or edits the query; changed reports the latter.
func (p *Picker) Update(msg tea.Msg) (changed bool, cmd tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && len(p.Items) > 0 {
		n := len(p.Items)
		switch k.String() {
		case "up", "ctrl+k", "shift+tab":
			p.selected = (p.selected + n - 1) % n
			return false, nil
		case "down", "ctrl+j", "tab":
			p.selected = (p.selected + 1) % n
			return false, nil
		case "pgup":
			p.selected = max(0, p.selected-10)
			return false, nil
		case "pgdown":
			p.selected = min(n-1, p.selected+10)
			return false, nil
		}
	}
	before := p.input.Value()
	p.input, cmd = p.input.Update(msg)
	return p.input.Value() != before, cmd
}

const previewLines = 3

// View draws the picker within maxWidth x maxHeight cells. Its size does not
// depend on the results, so it stays still while typing.
func (p *Picker) View(st styles.Styles, maxWidth, maxHeight int) string {
	width, height := min(76, maxWidth), min(22, maxHeight)
	inner, rows := width-FrameWidth, height-FrameHeight-2
	preview := p.Preview && rows >= previewLines+4
	if preview {
		rows -= previewLines + 1
	}
	lines := []string{
		st.Accent.Render("› ") + StyleInput(p.input, st, inner-3).View(),
		st.Faint.Render(strings.Repeat("─", inner)),
	}
	offset := ScrollOffset(len(p.Items), rows, p.selected)
	for i := range rows {
		n := offset + i
		switch {
		case n < len(p.Items):
			it := p.Items[n]
			left := append([]Segment{{it.Icon + " ", st.Muted}}, Marked(it.Label, st.Text, st.Accent.Bold(true))...)
			lines = append(lines, Row(st, left, []Segment{{it.Hint, st.Muted}}, inner, n == p.selected, true))
		case i == 0:
			lines = append(lines, "  "+st.Muted.Render(p.Message))
		default:
			lines = append(lines, "")
		}
	}
	if preview {
		lines = append(lines, st.Faint.Render(strings.Repeat("─", inner)))
		if it, ok := p.Current(); ok {
			lines = append(lines, wrapMarked(it.Preview, inner, st.Muted, st.Accent.Bold(true))...)
		}
	}
	return Panel(st, p.Title, lines, 0, width, height, true)
}

// Marked splits text at the search package's match markers.
func Marked(s string, plain, match lipgloss.Style) []Segment {
	var out []Segment
	for s != "" {
		before, rest, found := strings.Cut(s, search.MatchStart)
		if before != "" {
			out = append(out, Segment{before, plain})
		}
		if !found {
			break
		}
		hit, after, _ := strings.Cut(rest, search.MatchEnd)
		out = append(out, Segment{hit, match})
		s = after
	}
	return out
}

func wrapMarked(s string, width int, plain, match lipgloss.Style) []string {
	var b strings.Builder
	for _, seg := range Marked(strings.Join(strings.Fields(s), " "), plain, match) {
		b.WriteString(seg.Style.Render(seg.Text))
	}
	lines := strings.Split(lipgloss.Wrap(b.String(), width, ""), "\n")
	return lines[:min(previewLines, len(lines))]
}
