package components

import (
	"charm.land/bubbles/v2/textinput"

	"github.com/bugloper/terminote/internal/tui/styles"
)

// NewInput returns a bare single-line text field.
func NewInput() textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	s := in.Styles()
	s.Cursor.Blink = false // a blinking cursor would start a timer per key press
	in.SetStyles(s)
	return in
}

// StyleInput returns a copy of in, themed and sized for drawing.
func StyleInput(in textinput.Model, st styles.Styles, width int) textinput.Model {
	s := in.Styles()
	s.Focused.Text, s.Blurred.Text = st.Text, st.Text
	s.Focused.Placeholder, s.Blurred.Placeholder = st.Muted, st.Muted
	s.Cursor.Color = st.Accent.GetForeground()
	in.SetStyles(s)
	in.SetWidth(max(1, width))
	return in
}
