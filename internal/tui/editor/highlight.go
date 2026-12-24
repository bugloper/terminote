package editor

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// span styles the bytes [start, end) of a line; later spans win.
type span struct {
	start, end int
	style      lipgloss.Style
}

var (
	heading    = regexp.MustCompile(`^#{1,6}(\s|$)`)
	rule       = regexp.MustCompile(`^\s*([-*_])(\s*[-*_]){2,}\s*$`)
	listMarker = regexp.MustCompile(`^\s*([-*+]|\d+[.)])\s`)
	taskMarker = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(\[[ xX]\])(\s.*)?$`)
	quote      = regexp.MustCompile(`^\s*>`)

	inline = []struct {
		pattern *regexp.Regexp
		style   func(styles.Styles) lipgloss.Style
	}{
		{regexp.MustCompile(`\*[^*\s][^*]*\*|\b_[^_\s][^_]*_\b`), func(s styles.Styles) lipgloss.Style { return s.Text.Italic(true) }},
		{regexp.MustCompile(`\*\*[^*]+\*\*|__[^_]+__`), func(s styles.Styles) lipgloss.Style { return s.Strong }},
		{regexp.MustCompile(`~~[^~]+~~`), func(s styles.Styles) lipgloss.Style { return s.Muted.Strikethrough(true) }},
		{regexp.MustCompile(`!?\[[^\]\n]*\]\([^)\n]*\)|https?://[^\s)>]+`), func(s styles.Styles) lipgloss.Style { return s.Accent }},
		{regexp.MustCompile(`\[\[[^\[\]\n]+\]\]`), func(s styles.Styles) lipgloss.Style { return s.Accent.Underline(true) }},
		{regexp.MustCompile("`[^`]+`"), func(s styles.Styles) lipgloss.Style { return s.Success }},
	}
)

// Checkboxes as they are drawn. The text keeps its Markdown form.
const (
	emptyBox   = "☐"
	checkedBox = "☑"
)

// boxAt finds the checkbox of a checklist line: where its marker begins, and
// the byte range of its brackets.
func boxAt(line string) (marker, open, end int, ok bool) {
	m := taskMarker.FindStringSubmatchIndex(line)
	if m == nil {
		return 0, 0, 0, false
	}
	return len(line) - len(strings.TrimLeft(line, " \t")), m[2], m[3], true
}

// drawBox returns what to show in place of some bytes of a checklist line. The
// width stays the same, so nothing else needs to know about it.
func drawBox(line string) map[int]string {
	marker, open, end, ok := boxAt(line)
	if !ok {
		return nil
	}
	box := checkedBox
	if line[open+1] == ' ' {
		box = emptyBox
	}
	shown := map[int]string{open: " ", open + 1: " ", end - 1: box}
	if strings.IndexByte("-*+", line[marker]) >= 0 { // a number stays visible
		shown[marker] = " "
	}
	return shown
}

// highlight styles one line of Markdown source.
func highlight(st styles.Styles, line string, inCode bool) []span {
	whole := func(s lipgloss.Style) []span { return []span{{0, len(line), s}} }
	switch {
	case inCode:
		return whole(st.Success)
	case heading.MatchString(line):
		return whole(st.Accent.Bold(true))
	case rule.MatchString(line):
		return whole(st.Muted)
	}
	spans := whole(st.Text)
	if quote.MatchString(line) {
		spans = whole(st.Muted.Italic(true))
	}
	if m := listMarker.FindStringSubmatchIndex(line); m != nil {
		spans = append(spans, span{m[2], m[3], st.Accent})
	}
	for _, r := range inline {
		for _, m := range r.pattern.FindAllStringIndex(line, -1) {
			spans = append(spans, span{m[0], m[1], r.style(st)})
		}
	}
	if m := taskMarker.FindStringSubmatchIndex(line); m != nil {
		box := st.Warning
		if !strings.Contains(line[m[2]:m[3]], " ") {
			box = st.Success
			if m[4] >= 0 {
				spans = append(spans, span{m[4], m[5], st.Muted.Strikethrough(true)})
			}
		}
		spans = append(spans, span{m[2], m[3], box})
	}
	return spans
}

// codeLines reports, for the lines [from, to), whether each is inside a fence.
func codeLines(lines []string, from, to int) []bool {
	out := make([]bool, 0, to-from)
	fence := ""
	for i := 0; i < to; i++ {
		mark, inCode := note.FenceMark(lines[i]), fence != ""
		switch {
		case fence == "" && mark != "":
			fence, inCode = mark, true
		case fence != "" && mark != "" && mark[0] == fence[0] && len(mark) >= len(fence) && strings.TrimSpace(lines[i]) == mark:
			fence = ""
		}
		if i >= from {
			out = append(out, inCode)
		}
	}
	return out
}
