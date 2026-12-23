package components

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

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

// Form is a small modal with single-line text fields.
type Form struct {
	Title string
	Err   string // shown until the next edit
	Busy  bool   // set while a submission is in flight; edits are ignored

	labels []string
	inputs []textinput.Model
	focus  int
}

// NewForm builds a form with the first field focused.
func NewForm(title string, labels ...string) *Form {
	f := &Form{Title: title, labels: labels}
	for range labels {
		in := textinput.New()
		in.Prompt = ""
		s := in.Styles()
		s.Cursor.Blink = false // a blinking cursor would start a timer per key press
		in.SetStyles(s)
		f.inputs = append(f.inputs, in)
	}
	f.inputs[0].Focus()
	return f
}

// Value returns the text of field i.
func (f *Form) Value(i int) string { return f.inputs[i].Value() }

// Update handles a key press or paste.
func (f *Form) Update(msg tea.Msg) (FormEvent, tea.Cmd) {
	if f.Busy {
		return FormNone, nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(k, keymap.Cancel):
			return FormCancel, nil
		case key.Matches(k, keymap.Submit):
			return FormSubmit, nil
		case key.Matches(k, keymap.NextField):
			return FormNone, f.move(1)
		case key.Matches(k, keymap.PrevField):
			return FormNone, f.move(-1)
		}
		f.Err = ""
	}
	var cmd tea.Cmd
	f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return FormNone, cmd
}

func (f *Form) move(delta int) tea.Cmd {
	f.inputs[f.focus].Blur()
	f.focus = (f.focus + delta + len(f.inputs)) % len(f.inputs)
	return f.inputs[f.focus].Focus()
}

// View draws the form no wider than maxWidth.
func (f *Form) View(st styles.Styles, maxWidth int) string {
	width := min(60, maxWidth)
	inner := width - FrameWidth
	var lines []string
	for i := range f.inputs {
		label := st.Muted.Render("  " + f.labels[i])
		if i == f.focus {
			label = st.Accent.Render("▌ ") + st.Strong.Render(f.labels[i])
		}
		in := f.inputs[i]
		s := in.Styles()
		s.Focused.Text, s.Blurred.Text = st.Text, st.Text
		s.Cursor.Color = st.Accent.GetForeground()
		in.SetStyles(s)
		in.SetWidth(inner - 3)
		lines = append(lines, label, "  "+in.View(), "")
	}
	switch {
	case f.Busy:
		lines = append(lines, "  "+st.Muted.Render("Saving…"))
	case f.Err != "":
		lines = append(lines, "  "+st.Danger.Render("! "+f.Err))
	default:
		var hints []string
		for _, b := range []key.Binding{keymap.Submit, keymap.NextField, keymap.Cancel} {
			hints = append(hints, st.Accent.Render(b.Help().Key)+" "+st.Muted.Render(b.Help().Desc))
		}
		lines = append(lines, "  "+strings.Join(hints, "  "))
	}
	return Panel(st, f.Title, lines, 0, width, len(lines)+FrameHeight, true)
}
