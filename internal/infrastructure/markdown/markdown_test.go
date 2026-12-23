package markdown

import (
	"strings"
	"testing"
	"unicode"
)

func TestRenderIsSafeForTheTerminal(t *testing.T) {
	t.Parallel()
	out, err := Render("a &#27;[2J &#27;]0;title&#7; &#x9b;31m b\n\n```\n\tcode\n```\n[site](https://example.com)", 60, true)
	if err != nil {
		t.Fatal(err)
	}
	rest := sequences.ReplaceAllString(out, "")
	if strings.ContainsFunc(rest, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) {
		t.Errorf("control characters survive: %q", out)
	}
	if !strings.Contains(rest, "    code") || !strings.Contains(rest, "https://example.com") {
		t.Errorf("content is missing: %q", rest)
	}
}
