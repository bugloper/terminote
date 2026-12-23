package components

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// FormEvent is what the user asked a form to do.
type FormEvent int

const (
	FormNone FormEvent = iota
	FormSubmit
	FormCancel
)

// Option is one choice of a select field.
type Option struct{ Value, Label string }

// Field describes one form field.
type Field struct {
	Key, Label, Value string
	Placeholder       string
	Lines             int // more than 1 makes a multi-line field
	// Options makes a select field. It may depend on the other values, such as
	// the sections of the chosen project.
	Options func(value func(key string) string) []Option
}

type field struct {
	Field
	input  textinput.Model
	area   textarea.Model
	choice string
	typed  string // letters typed to jump to an option
}

// Form is a modal with labelled fields.
type Form struct {
	Title string
	Err   string // shown until the next edit
	Busy  bool   // set while a submission is in flight; edits are ignored

	fields  []*field
	focus   int
	initial []string
	warned  bool // esc was pressed once with unsaved input
}

const areaLines = 4

// NewForm builds a form with the first field focused.
func NewForm(title string, fields ...Field) *Form {
	f := &Form{Title: title}
	for _, def := range fields {
		fl := &field{Field: def, choice: def.Value}
		switch {
		case def.Options != nil:
		case def.Lines > 1:
			fl.area = textarea.New()
			fl.area.Prompt, fl.area.ShowLineNumbers, fl.area.MaxHeight, fl.area.CharLimit = "", false, 0, 0
			s := fl.area.Styles()
			s.Cursor.Blink = false
			fl.area.SetStyles(s)
			fl.area.SetHeight(areaLines)
			fl.area.SetValue(def.Value)
		default:
			fl.input = NewInput()
			fl.input.Placeholder = def.Placeholder
			fl.input.SetValue(def.Value)
		}
		f.fields = append(f.fields, fl)
	}
	f.fields[0].setFocus(true)
	for _, fl := range f.fields {
		f.initial = append(f.initial, f.Value(fl.Key))
	}
	return f
}

func (fl *field) setFocus(on bool) {
	switch {
	case fl.Options != nil:
	case fl.Lines > 1 && on:
		fl.area.Focus()
	case fl.Lines > 1:
		fl.area.Blur()
	case on:
		fl.input.Focus()
	default:
		fl.input.Blur()
	}
}

// Value returns the current value of a field.
func (f *Form) Value(name string) string {
	for _, fl := range f.fields {
		if fl.Key != name {
			continue
		}
		switch {
		case fl.Options != nil:
			opts := fl.Options(f.Value)
			if i := optionIndex(opts, fl.choice); i < len(opts) {
				return opts[i].Value
			}
			return ""
		case fl.Lines > 1:
			return fl.area.Value()
		default:
			return fl.input.Value()
		}
	}
	return ""
}

// optionIndex finds value, falling back to the first option when it is no
// longer offered.
func optionIndex(opts []Option, value string) int {
	return max(0, slices.IndexFunc(opts, func(o Option) bool { return o.Value == value }))
}

func (f *Form) dirty() bool {
	for i, fl := range f.fields {
		if f.Value(fl.Key) != f.initial[i] {
			return true
		}
	}
	return false
}

// Update handles a key press or paste.
func (f *Form) Update(msg tea.Msg) (FormEvent, tea.Cmd) {
	if f.Busy {
		return FormNone, nil
	}
	fl := f.fields[f.focus]
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if key.Matches(k, keymap.Cancel) {
			if f.dirty() && !f.warned {
				f.warned, f.Err = true, "Press esc again to discard your changes"
				return FormNone, nil
			}
			return FormCancel, nil
		}
		f.Err, f.warned = "", false
		switch {
		case key.Matches(k, keymap.SubmitArea):
			return FormSubmit, nil
		case key.Matches(k, keymap.Submit) && fl.Lines <= 1:
			return FormSubmit, nil
		case key.Matches(k, keymap.NextField), k.String() == "down" && fl.Lines <= 1:
			f.move(1)
			return FormNone, nil
		case key.Matches(k, keymap.PrevField), k.String() == "up" && fl.Lines <= 1:
			f.move(-1)
			return FormNone, nil
		}
		if fl.Options != nil {
			f.choose(fl, k)
			return FormNone, nil
		}
	}
	var cmd tea.Cmd
	switch {
	case fl.Options != nil:
	case fl.Lines > 1:
		fl.area, cmd = fl.area.Update(msg)
	default:
		fl.input, cmd = fl.input.Update(msg)
	}
	return FormNone, cmd
}

// choose steps through options, or jumps to the one whose label starts with
// the letters typed.
func (f *Form) choose(fl *field, k tea.KeyPressMsg) {
	opts := fl.Options(f.Value)
	if len(opts) == 0 {
		return
	}
	i := optionIndex(opts, fl.choice)
	switch k.String() {
	case "left":
		i, fl.typed = (i+len(opts)-1)%len(opts), ""
	case "right", "space":
		i, fl.typed = (i+1)%len(opts), ""
	default:
		if k.Text == "" {
			return
		}
		match := func(prefix string) int {
			return slices.IndexFunc(opts, func(o Option) bool {
				return strings.HasPrefix(strings.ToLower(o.Label), strings.ToLower(prefix))
			})
		}
		fl.typed += k.Text
		j := match(fl.typed)
		if j < 0 { // start a new word
			fl.typed = k.Text
			j = match(fl.typed)
		}
		if j < 0 {
			fl.typed = ""
			return
		}
		i = j
	}
	fl.choice = opts[i].Value
}

func (f *Form) move(delta int) {
	f.fields[f.focus].setFocus(false)
	f.focus = (f.focus + delta + len(f.fields)) % len(f.fields)
	f.fields[f.focus].typed = ""
	f.fields[f.focus].setFocus(true)
}

// View draws the form within maxWidth x maxHeight cells, scrolling to the
// focused field when it does not fit.
func (f *Form) View(st styles.Styles, maxWidth, maxHeight int) string {
	width := min(68, maxWidth)
	inner := width - FrameWidth
	labelWidth := 0
	for _, fl := range f.fields {
		labelWidth = max(labelWidth, ansi.StringWidth(fl.Label))
	}
	labelWidth += 4
	free := inner - labelWidth - 1
	lines, focusLine := []string{""}, 0
	for i, fl := range f.fields {
		label := st.Muted.Render(Fit("  "+fl.Label, labelWidth))
		focused := i == f.focus
		if focused {
			label = st.Accent.Render("▌ ") + st.Strong.Render(Fit(fl.Label, labelWidth-2))
			focusLine = len(lines)
		}
		switch {
		case fl.Options != nil:
			text := "None"
			if opts := fl.Options(f.Value); len(opts) > 0 {
				text = opts[optionIndex(opts, fl.choice)].Label
			}
			text = ansi.Truncate(text, free-4, "…")
			if focused {
				text = st.Text.Render(text) + st.Accent.Render(" ‹ ›")
			} else {
				text = st.Text.Render(text)
			}
			lines = append(lines, label+text)
		case fl.Lines > 1:
			area := fl.area
			s := area.Styles()
			for _, state := range []*textarea.StyleState{&s.Focused, &s.Blurred} {
				state.Base, state.Text, state.CursorLine, state.EndOfBuffer = st.Text, st.Text, st.Text, st.Faint
			}
			s.Cursor.Color = st.Accent.GetForeground()
			area.SetStyles(s)
			area.SetWidth(max(4, free))
			for j, l := range strings.Split(area.View(), "\n") {
				if j > 0 {
					label = strings.Repeat(" ", labelWidth)
				}
				lines = append(lines, label+l)
			}
		default:
			lines = append(lines, label+StyleInput(fl.input, st, free-1).View())
		}
	}
	lines = append(lines, "")
	switch {
	case f.Busy:
		lines = append(lines, "  "+st.Muted.Render("Saving…"))
	case f.Err != "":
		for _, l := range Wrap("! "+f.Err, inner-2) {
			lines = append(lines, "  "+st.Danger.Render(l))
		}
	default:
		hints := []key.Binding{keymap.Submit}
		if f.fields[f.focus].Lines > 1 {
			hints = []key.Binding{keymap.SubmitArea}
		}
		if f.fields[f.focus].Options != nil {
			hints = append(hints, keymap.Choose)
		}
		if len(f.fields) > 1 {
			hints = append(hints, keymap.NextField)
		}
		var parts []string
		for _, b := range append(hints, keymap.Cancel) {
			parts = append(parts, st.Accent.Render(b.Help().Key)+" "+st.Muted.Render(b.Help().Desc))
		}
		lines = append(lines, "  "+strings.Join(parts, "  "))
	}
	height := min(len(lines)+FrameHeight, maxHeight)
	offset := ScrollOffset(len(lines), height-FrameHeight, focusLine)
	if f.Err != "" || f.Busy { // the message matters most right now
		offset = max(0, len(lines)-(height-FrameHeight))
	}
	return Panel(st, f.Title, lines, offset, width, height, true)
}
