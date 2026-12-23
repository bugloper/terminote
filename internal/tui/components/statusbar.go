package components

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/bugloper/terminote/internal/tui/styles"
)

// StatusBar draws one line: a message on the left and as many key hints as fit
// on the right. Hints are listed most important first.
func StatusBar(st styles.Styles, message string, hints []key.Binding, width int) string {
	message = ansi.Truncate(message, width-2, "…")
	free := width - 3 - ansi.StringWidth(message)
	var shown []string
	for _, h := range hints {
		help := h.Help()
		w := ansi.StringWidth(help.Key+" "+help.Desc) + 2
		if w > free {
			break
		}
		free -= w
		shown = append(shown, st.Accent.Render(help.Key)+" "+st.Muted.Render(help.Desc))
	}
	right := strings.Join(shown, "  ")
	gap := width - 2 - ansi.StringWidth(message) - ansi.StringWidth(right)
	return " " + message + strings.Repeat(" ", max(0, gap)) + right + " "
}
