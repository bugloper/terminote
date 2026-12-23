// Package screens turns application data into the content of each screen.
package screens

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// Kind identifies a screen, or the kind of thing a row stands for.
type Kind string

// The first five are also the accepted values of default_view.
const (
	Overview Kind = "overview"
	Today    Kind = "today"
	Tasks    Kind = "tasks"
	Notes    Kind = "notes"
	Calendar Kind = "calendar"
	Tags     Kind = "tags"
	Daily    Kind = "daily"
	Archived Kind = "archived"
	Settings Kind = "settings"

	// Screens about one thing; ID says which.
	Project Kind = "project"
	Task    Kind = "task"
	Note    Kind = "note"
	Tag     Kind = "tag"
	Day     Kind = "day" // ID is a date

	// Rows that are not screens.
	Section    Kind = "section"
	Milestone  Kind = "milestone"
	Setting    Kind = "setting"
	NewProject Kind = "new-project"
	OpenDaily  Kind = "open-daily" // ID is a date; creates the note if needed
	NewNote    Kind = "new-note"   // ID is the title of an unresolved link
)

// Route is a navigable place or a selectable row.
type Route struct {
	Kind Kind
	ID   string
}

// Context is everything a screen needs in order to draw.
type Context struct {
	Styles    styles.Styles
	Workspace workspace.Workspace
	Config    config.Config
	Data      *library.Snapshot
	Loaded    bool // false until the first load finishes
	Now       time.Time
	Width     int // cells available for a line

	TaskView task.View
	TaskSort task.Sort
	Filter   string
	Marked   map[string]bool // task ids
	Day      domain.Date     // selected on the calendar
}

func (c Context) today() domain.Date { return domain.DateOf(c.Now) }

func (c Context) when(t time.Time) string {
	return t.In(c.Now.Location()).Format("2 Jan 2006 15:04")
}

// Line is one line of a page. A line with a Route can be selected. Draw runs
// only for visible lines, so long lists stay cheap.
type Line struct {
	Text  string
	Draw  func(selected, focused bool) string
	Route Route
}

// Page is a screen's content.
type Page struct {
	Title string
	Lines []Line

	items   []int
	indexed int // len(Lines) when items was computed
}

// Items returns the indices of the selectable lines.
func (p *Page) Items() []int {
	if p.indexed != len(p.Lines) {
		p.items, p.indexed = nil, len(p.Lines)
		for i, l := range p.Lines {
			if l.Route.Kind != "" {
				p.items = append(p.items, i)
			}
		}
	}
	return p.items
}

func (p *Page) text(lines ...string) {
	for _, l := range lines {
		p.Lines = append(p.Lines, Line{Text: l})
	}
}

func (p *Page) heading(c Context, s string) {
	if len(p.Lines) > 0 {
		p.text("")
	}
	p.text(c.Styles.Muted.Render(strings.ToUpper(s)))
}

func (p *Page) wrapped(c Context, st lipgloss.Style, s string) {
	for _, l := range components.Wrap(s, c.Width) {
		p.text(st.Render(l))
	}
}

func (p *Page) row(c Context, r Route, left, right func() []components.Segment) {
	p.Lines = append(p.Lines, Line{Route: r, Draw: func(selected, focused bool) string {
		var tail []components.Segment
		if right != nil {
			tail = right()
		}
		return components.Row(c.Styles, left(), tail, c.Width, selected, focused)
	}})
}

// simple adds a row with an icon, a label and an optional hint.
func (p *Page) simple(c Context, r Route, icon, label, hint string, iconStyle lipgloss.Style) {
	p.row(c, r, func() []components.Segment {
		return []components.Segment{{Text: icon + " ", Style: iconStyle}, {Text: label, Style: c.Styles.Text}}
	}, func() []components.Segment {
		return []components.Segment{{Text: hint, Style: c.Styles.Muted}}
	})
}

// empty explains an empty list and how to fill it.
func (p *Page) empty(c Context, message string, keyHints ...string) {
	if !c.Loaded {
		p.text("", c.Styles.Muted.Render("Loading…"))
		return
	}
	p.text("")
	p.wrapped(c, c.Styles.Muted, message)
	if len(keyHints) > 0 {
		p.text("")
	}
	for _, h := range keyHints {
		k, desc, _ := strings.Cut(h, " ")
		p.text(c.Styles.Accent.Render(k) + " " + c.Styles.Text.Render(desc))
	}
}

// field adds a label and value, on one line when they fit.
func (p *Page) field(c Context, name, value string, style lipgloss.Style) {
	const labelWidth = 11
	if value == "" {
		return
	}
	if lipgloss.Width(value) <= c.Width-labelWidth && !strings.Contains(value, "\n") {
		p.text(c.Styles.Muted.Render(components.Fit(name, labelWidth)) + style.Render(value))
		return
	}
	p.text(c.Styles.Muted.Render(name))
	p.wrapped(c, style, value)
}

// matchWords reports whether every word of filter occurs in text or, written
// as #tag, among tags.
func matchWords(filter, text string, tags []string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(filter)) {
		if name, ok := strings.CutPrefix(w, "#"); ok && name != "" {
			if !slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, name) }) {
				return false
			}
		} else if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// Plural counts things.
func Plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
