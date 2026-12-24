package editor

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bugloper/terminote/internal/tui/styles"
)

type fakeClipboard struct {
	text   string
	broken bool
}

func (c *fakeClipboard) Read() (string, error) {
	if c.broken {
		return "", errors.New("no clipboard")
	}
	return c.text, nil
}

func (c *fakeClipboard) Write(s string) error {
	if c.broken {
		return errors.New("no clipboard")
	}
	c.text = s
	return nil
}

func edit(text string) *Model {
	m := New(&fakeClipboard{})
	m.SetStyles(styles.New(true))
	m.SetValue(text)
	m.View(60, 12, true)
	return m
}

var special = map[string]rune{
	"enter": tea.KeyEnter, "tab": tea.KeyTab, "backspace": tea.KeyBackspace, "delete": tea.KeyDelete, "esc": tea.KeyEscape,
	"left": tea.KeyLeft, "right": tea.KeyRight, "up": tea.KeyUp, "down": tea.KeyDown, "home": tea.KeyHome, "end": tea.KeyEnd,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
}

// press sends keys: names such as "ctrl+shift+left", or text to type after ":".
func (m *Model) press(keys ...string) *Model {
	for _, k := range keys {
		if text, ok := strings.CutPrefix(k, ":"); ok {
			for _, r := range text {
				m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			}
			continue
		}
		var msg tea.KeyPressMsg
		parts := strings.Split(k, "+")
		for _, p := range parts[:len(parts)-1] {
			msg.Mod |= map[string]tea.KeyMod{"ctrl": tea.ModCtrl, "alt": tea.ModAlt, "shift": tea.ModShift}[p]
		}
		name := parts[len(parts)-1]
		if c, ok := special[name]; ok {
			msg.Code = c
		} else {
			msg.Code = []rune(name)[0]
		}
		if k == "esc" {
			m.Escape()
			continue
		}
		m.Update(msg)
	}
	return m
}

func want(t *testing.T, m *Model, text string) {
	t.Helper()
	if got := m.Value(); got != text {
		t.Errorf("text = %q, want %q", got, text)
	}
}

func TestEditing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		start string
		keys  []string
		want  string
	}{
		"type and erase":            {"", []string{":héllo", "backspace", "backspace", ":p"}, "hélp"},
		"graphemes are whole":       {"", []string{":a👨‍👩‍👧b", "left", "backspace"}, "ab"},
		"combining marks are whole": {"e\u0301x", []string{"right", "backspace"}, "x"},
		"join lines":                {"ab\ncd", []string{"down", "home", "backspace"}, "abcd"},
		"delete forward joins":      {"ab\ncd", []string{"end", "delete"}, "abcd"},
		"word erase":                {"one two  three", []string{"end", "ctrl+w", "ctrl+w"}, "one "},
		"kill to end":               {"one two", []string{"ctrl+right", "ctrl+k"}, "one "},
		"replace selection":         {"one two", []string{"ctrl+shift+right", ":X"}, "Xtwo"},
		"select all":                {"a\nb", []string{"ctrl+a", ":z"}, "z"},
		"cut and paste":             {"one two", []string{"ctrl+shift+right", "ctrl+x", "end", "ctrl+v"}, "twoone "},
		"copy keeps text":           {"ab", []string{"shift+right", "ctrl+c", "end", "ctrl+v"}, "aba"},
		"bold selection":            {"word", []string{"ctrl+a", "ctrl+b"}, "**word**"},
		"bold empty":                {"", []string{"ctrl+b", ":x"}, "**x**"},
		"list continues":            {"- one", []string{"end", "enter", ":two"}, "- one\n- two"},
		"empty item ends list":      {"- one", []string{"end", "enter", "enter", ":x"}, "- one\nx"},
		"numbers count up":          {"  9. a", []string{"end", "enter", ":b"}, "  9. a\n  10. b"},
		"checklist continues open":  {"- [x] a", []string{"end", "enter", ":b"}, "- [x] a\n- [ ] b"},
		"quote continues":           {"> a", []string{"end", "enter", ":b"}, "> a\n> b"},
		"no lists inside code":      {"```\n- a", []string{"ctrl+end", "enter"}, "```\n- a\n"},
		"indent item":               {"- a", []string{"tab", "tab", "shift+tab", ":x"}, "  x- a"},
		"indent selection":          {"a\nb", []string{"ctrl+a", "tab"}, "  a\n  b"},
		"toggle checkbox":           {"- [ ] a", []string{"ctrl+t"}, "- [x] a"},
		"make a checkbox":           {"  plain", []string{"end", "ctrl+t", ":!"}, "  - [ ] plain!"},
		"checkbox from a bullet":    {"- plain", []string{"end", "ctrl+t", ":!"}, "- [ ] plain!"},
		"checkbox from a number":    {"1. plain", []string{"end", "ctrl+t", ":!"}, "1. [ ] plain!"},
		"checkbox on an empty line": {"", []string{"ctrl+t", ":x"}, "- [ ] x"},
		"undo a new checkbox":       {"plain", []string{"ctrl+t", "ctrl+z"}, "plain"},
		"no checkbox inside code":   {"```\nx", []string{"ctrl+end", "ctrl+t"}, "```\nx"},
	} {
		t.Run(name, func(t *testing.T) { want(t, edit(tc.start).press(tc.keys...), tc.want) })
	}
}

func TestUndoRedo(t *testing.T) {
	t.Parallel()
	m := edit("").press(":one two", "enter", ":three")
	m.press("ctrl+z")
	want(t, m, "one two\n")
	m.press("ctrl+z", "ctrl+z")
	want(t, m, "one")
	m.press("ctrl+z", "ctrl+z") // one step more than there is
	want(t, m, "")
	m.press("ctrl+y", "ctrl+y")
	want(t, m, "one two")
	m.press(":!", "ctrl+y") // typing discards what could be redone
	want(t, m, "one two!")
}

func TestBrokenClipboardStillCopies(t *testing.T) {
	t.Parallel()
	m := New(&fakeClipboard{broken: true})
	m.SetValue("ab")
	want(t, m.press("ctrl+a", "ctrl+c", "end", "ctrl+v"), "abab")
}

func TestPasteIsCleaned(t *testing.T) {
	t.Parallel()
	m := edit("")
	m.Update(tea.PasteMsg{Content: "a\r\nb\x1b[31mc"})
	want(t, m, "a\nb[31mc")
}

func TestFindAndReplace(t *testing.T) {
	t.Parallel()
	m := edit("Cat cat\nconcat").press("ctrl+f", ":cat")
	if from, _, _ := m.buf.selection(); from != (pos{0, 0}) {
		t.Errorf("first match at %v", from)
	}
	m.press("enter", "enter", "enter") // wraps around
	if from, _, _ := m.buf.selection(); from != (pos{0, 0}) {
		t.Errorf("after wrapping: %v", from)
	}
	m.press("up")
	if from, _, _ := m.buf.selection(); from != (pos{1, 3}) {
		t.Errorf("previous match at %v", from)
	}
	m.press("ctrl+r", "tab", ":dog", "enter")
	want(t, m, "Cat cat\ncondog")
	m.press("ctrl+a")
	want(t, m, "dog dog\ncondog")
	m.press("esc", "ctrl+z")
	want(t, m, "Cat cat\ncondog")

	m = edit("Cat cat $1").press("ctrl+r", ":Cat", "tab", ":$1", "ctrl+a") // capitals match exactly
	want(t, m, "$1 cat $1")
}

func TestLinkCompletion(t *testing.T) {
	t.Parallel()
	m := edit("")
	m.SetTitles([]string{"Architecture", "Archive", "Zebra"})
	m.press(":see [[arc", "down", "enter", ":!")
	if v := m.Value(); v != "see [[Archive]]!" && v != "see [[Architecture]]!" {
		t.Errorf("completed to %q", v)
	}
	if title, ok := edit("see [[A b#x|y]]").press("end").LinkAtCursor(); !ok || title != "A b" {
		t.Errorf("link = %q, %v", title, ok)
	}
	m = edit("")
	m.SetTitles([]string{"Zebra"})
	m.press(":[[z")
	if !strings.Contains(ansi.Strip(strings.Join(m.View(40, 5, true), "\n")), "Zebra") {
		t.Error("the list is not visible")
	}
	if !m.Escape() || m.complete.open {
		t.Error("esc did not close the list")
	}
	m.press("enter")
	want(t, m, "[[z\n")
}

func TestVim(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		start string
		keys  []string
		want  string
	}{
		"insert and append":    {"b", []string{":ia", "esc", ":Ac", "esc"}, "abc"},
		"normal does not type": {"abc", []string{":qz"}, "abc"},
		"delete word":          {"one two three", []string{":wdw"}, "one three"},
		"counted delete":       {"one two three", []string{":d2w"}, "three"},
		"count before":         {"a\nb\nc\nd", []string{":2dd"}, "c\nd"},
		"change word":          {"one two", []string{":cwsix", "esc"}, "six two"},
		"delete last line":     {"a\nb", []string{":Gdd"}, "a"},
		"delete only line":     {"a", []string{":dd"}, ""},
		"yank line and put":    {"a\nb", []string{":yyjp"}, "a\nb\na"},
		"put before":           {"a\nb", []string{":jyyggP"}, "b\na\nb"},
		"delete to end":        {"one two", []string{":wD"}, "one "},
		"x with count":         {"abcd", []string{":2x"}, "cd"},
		"x and put swaps":      {"ab", []string{":xp"}, "ba"},
		"open lines":           {"m", []string{":oz", "esc", ":Oy", "esc"}, "m\ny\nz"},
		"visual delete":        {"abcd", []string{":lvld"}, "ad"},
		"visual line":          {"a\nb\nc", []string{":Vjd"}, "c"},
		"undo redo":            {"abc", []string{":xxu", "ctrl+r", ":u"}, "bc"},
		"delete down":          {"a\nb\nc", []string{":dj"}, "c"},
		"unknown cancels":      {"abc", []string{":dzx"}, "bc"},
		"dgg":                  {"a\nb\nc", []string{":jdgg"}, "c"},
		"dollar delete":        {"abc", []string{":ld$"}, "a"},
		"search":               {"ab cd ab", []string{":/ab", "enter", "esc", ":x"}, "ab cd b"},
		"search next":          {"ab cd ab ab", []string{":/ab", "esc", ":nnx"}, "ab cd ab b"},
		"search previous":      {"ab cd ab", []string{":/ab", "esc", ":Nx"}, "ab cd b"},
	} {
		t.Run(name, func(t *testing.T) {
			m := edit(tc.start)
			m.SetVim(true)
			want(t, m.press(tc.keys...), tc.want)
		})
	}
	m := edit("x")
	m.SetVim(true)
	if m.press(":i"); !m.Escape() || m.Escape() {
		t.Error("esc should leave insert mode, and then have nothing left to do")
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		line  string
		width int
		want  string
	}{
		{"", 5, ""}, {"abcde", 5, "abcde"}, {"abcdef", 5, "abcde|f"},
		{"one two three", 8, "one two |three"}, {"a bbbbbbbbb", 5, "a |bbbbb|bbbb"},
		{"日本語", 5, "日本|語"}, {"aa bb cc dd", 6, "aa bb |cc dd"},
	} {
		var parts []string
		for _, r := range wrap(tc.line, tc.width) {
			parts = append(parts, tc.line[r.start:r.end])
		}
		if got := strings.Join(parts, "|"); got != tc.want {
			t.Errorf("wrap(%q, %d) = %q, want %q", tc.line, tc.width, got, tc.want)
		}
	}
}

func TestVerticalMovementKeepsColumn(t *testing.T) {
	t.Parallel()
	m := edit("long line here\nab\nlong line here").press("ctrl+right", "ctrl+right", "down", "down")
	if m.buf.cur != (pos{2, 10}) {
		t.Errorf("cursor = %v, want column 10 of line 3", m.buf.cur)
	}
}

func TestClick(t *testing.T) {
	t.Parallel()
	m := edit("one\ntwo\nthree")
	m.Click(m.gutter+1, 1, false)
	want(t, m.press(":X"), "one\ntXwo\nthree")
	m.Click(500, 500, false)
	want(t, m.press(":!"), "one\ntXwo\nthree!")
}

// TestRandomKeys throws random input at the editor and checks what must always
// hold: valid positions, exact frame size, and an undo history that leads back.
func TestRandomKeys(t *testing.T) {
	t.Parallel()
	keys := []string{"enter", "tab", "shift+tab", "backspace", "delete", "left", "right", "up", "down", "shift+left", "shift+right",
		"shift+up", "shift+down", "home", "end", "pgup", "pgdown", "ctrl+left", "ctrl+right", "ctrl+w", "ctrl+u", "ctrl+k", "ctrl+z",
		"ctrl+y", "ctrl+a", "ctrl+c", "ctrl+x", "ctrl+v", "ctrl+t", "ctrl+b", "alt+i", "ctrl+f", "ctrl+r", "esc", "ctrl+home", "ctrl+end",
		":- [ ] item", ":[[no", ":日本", ":👩‍🚀", ":हिन्दी ", ":word ", ":`x` **b** ", ":3dd", ":p", ":v", ":V", ":cw", ":G", ":o", ":```", ":\t"}
	for seed := range uint64(40) {
		rng := rand.New(rand.NewPCG(seed, 1))
		m := edit("# Title\n\nSome *text* with `code` and [[link]].\n- [ ] todo\n\t1. x")
		m.SetTitles([]string{"Note", "Nothing"})
		m.SetVim(seed%2 == 1)
		start := m.Value()
		for step := range 250 {
			k := keys[rng.IntN(len(keys))]
			m.press(k)
			w, h := 6+rng.IntN(70), 1+rng.IntN(15)
			lines := m.View(w, h, step%3 > 0)
			if len(lines) != h {
				t.Fatalf("seed %d, %q: %d lines, want %d", seed, k, len(lines), h)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) != w {
					t.Fatalf("seed %d, %q: width %d, want %d: %q", seed, k, ansi.StringWidth(l), w, ansi.Strip(l))
				}
			}
			for _, p := range []*pos{&m.buf.cur, m.buf.anchor} {
				if p != nil && (p.line >= len(m.buf.lines) || p.col > len(m.buf.lines[p.line])) {
					t.Fatalf("seed %d, %q: position %v is outside the text", seed, k, *p)
				}
			}
		}
		if len(m.buf.undo) < maxUndo {
			for len(m.buf.undo) > 0 {
				m.buf.undoEdit()
			}
			if m.Value() != start {
				t.Fatalf("seed %d: undoing everything gave %q", seed, m.Value())
			}
		}
	}
}

func BenchmarkTypingInLongNote(b *testing.B) {
	m := edit(strings.Repeat("A line of *Markdown* with some `code` in it.\n", 20000))
	m.press("ctrl+end")
	for b.Loop() {
		m.press(":a")
		m.View(120, 60, true)
	}
}

func TestCheckboxesAreDrawnAndClickable(t *testing.T) {
	t.Parallel()
	m := edit("text\n- [ ] one\n- [x] two\n1. [ ] three\n```\n- [ ] code")
	screen := func() string { return ansi.Strip(strings.Join(m.View(40, 8, true), "\n")) }
	for _, w := range []string{"    ☐ one", "    ☑ two", "1.   ☐ three", "- [ ] code"} {
		if !strings.Contains(screen(), w) {
			t.Errorf("screen lacks %q:\n%s", w, screen())
		}
	}
	m.Click(m.gutter+4, 1, false)
	m.Click(m.gutter+4, 2, false)
	m.Click(m.gutter+4, 5, false) // code is only text
	want(t, m, "text\n- [x] one\n- [ ] two\n1. [ ] three\n```\n- [ ] code")
	m.Click(m.gutter+6, 1, false)
	if m.buf.cur != (pos{1, 6}) || !strings.Contains(screen(), "☑ one") {
		t.Errorf("cursor at %v:\n%s", m.buf.cur, screen())
	}
	m.press("left", "left") // onto the marker, which shows as Markdown
	if !strings.Contains(screen(), "- [x] one") {
		t.Errorf("the marker cannot be edited:\n%s", screen())
	}
}
