// Package markdown renders Markdown and reads and writes its front matter.
package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"go.yaml.in/yaml/v3"
)

// Render draws content for a terminal, wrapped to width.
func Render(content string, width int, dark bool) (string, error) {
	style := styles.LightStyleConfig
	if dark {
		style = styles.DarkStyleConfig
	}
	var none uint
	style.Document.Margin = &none
	style.Document.BlockPrefix, style.Document.BlockSuffix = "", ""
	for _, h := range []*ansi.StyleBlock{&style.H2, &style.H3, &style.H4, &style.H5, &style.H6} {
		h.Prefix = "" // show headings, not their markup
	}
	style.Task.Ticked, style.Task.Unticked = "☑ ", "☐ "
	underline := true
	style.H2.Underline = &underline
	r, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(max(10, width)))
	if err != nil {
		return "", fmt.Errorf("prepare preview: %w", err)
	}
	out, err := r.Render(strings.ReplaceAll(content, "\t", "    "))
	if err != nil {
		return "", fmt.Errorf("render preview: %w", err)
	}
	return strings.Trim(clean(out), "\n"), nil
}

// sequences matches the escape sequences that styles and links consist of.
var sequences = regexp.MustCompile("\x1b\\[[0-9;:]*m|\x1b\\]8;[^\x00-\x1f\x7f]*(?:\x07|\x1b\\\\)")

// clean drops every other control character. Markdown can spell them as
// entities such as &#27;, and the terminal would obey them.
func clean(s string) string {
	var b strings.Builder
	plain := func(s string) {
		b.WriteString(strings.Map(func(r rune) rune {
			if r != '\n' && unicode.IsControl(r) {
				return -1
			}
			return r
		}, s))
	}
	last := 0
	for _, m := range sequences.FindAllStringIndex(s, -1) {
		plain(s[last:m[0]])
		b.WriteString(s[m[0]:m[1]])
		last = m[1]
	}
	plain(s[last:])
	return b.String()
}

// Meta is the front matter of an exported note.
type Meta struct {
	ID      string   `yaml:"id,omitempty"`
	Title   string   `yaml:"title,omitempty"`
	Project string   `yaml:"project,omitempty"`
	Tags    []string `yaml:"tags,omitempty"`
	Created string   `yaml:"created,omitempty"`
	Updated string   `yaml:"updated,omitempty"`
}

const fence = "---\n"

// Join puts front matter before a document.
func Join(m Meta, body string) (string, error) {
	head, err := yaml.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("write front matter: %w", err)
	}
	return fence + string(head) + fence + "\n" + body, nil
}

// Split separates front matter from a document. Front matter that is absent,
// or not understood, is left in the body so that nothing is lost.
func Split(doc string) (Meta, string) {
	doc = strings.ReplaceAll(strings.TrimPrefix(doc, "\uFEFF"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(doc, fence)
	if !ok {
		return Meta{}, doc
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return Meta{}, doc
	}
	var known map[string]any
	var m Meta
	if yaml.Unmarshal([]byte(head), &known) != nil || yaml.NewDecoder(bytes.NewReader([]byte(head))).Decode(&m) != nil {
		return Meta{}, doc
	}
	for k := range known {
		switch k {
		case "id", "title", "project", "tags", "created", "updated":
		default:
			return m, doc // keep fields we would otherwise drop
		}
	}
	return m, strings.TrimPrefix(body, "\n")
}
