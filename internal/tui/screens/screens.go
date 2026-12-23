package screens

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

// Context is everything a screen needs in order to draw.
type Context struct {
	Styles       styles.Styles
	Workspace    workspace.Workspace
	DatabasePath string
	Location     *time.Location
	Projects     []project.Project
	Loaded       bool // false until the first load finishes
	Width        int  // cells available for a line
	Focused      bool
	Selected     Route // the highlighted item, if this screen has items
}

// Item is a selectable line.
type Item struct {
	Line  int
	Route Route
}

// Page is a screen's rendered content.
type Page struct {
	Title string
	Lines []string
	Items []Item
}

func (p *Page) add(lines ...string) { p.Lines = append(p.Lines, lines...) }

// Selected returns the index of the item for r, defaulting to the first item,
// or -1 when nothing is selectable.
func (p Page) Selected(r Route) int {
	if len(p.Items) == 0 {
		return -1
	}
	return max(0, slices.IndexFunc(p.Items, func(i Item) bool { return i.Route == r }))
}

// Sidebar lists every destination. current marks the open screen.
func Sidebar(c Context, current Route) Page {
	p := Page{Title: "TermiNote"}
	item := func(r Route, icon, name string, iconStyle lipgloss.Style) {
		style := c.Styles.Text
		if r == current {
			style = c.Styles.Strong
		}
		p.Items = append(p.Items, Item{len(p.Lines), r})
		p.add(components.Row(c.Styles, []components.Segment{{Text: icon + " ", Style: iconStyle}, {Text: name, Style: style}},
			components.Segment{}, c.Width, r == c.Selected, c.Focused))
	}
	kinds := func(ks ...Kind) {
		for _, k := range ks {
			item(Route{Kind: k}, labels[k].icon, labels[k].name, c.Styles.Muted)
		}
	}
	p.add(c.Styles.Muted.Render("WORKSPACE"))
	kinds(Overview, Today, Tasks, Notes, Calendar)
	p.add("", c.Styles.Muted.Render("PROJECTS"))
	for _, pr := range unarchived(c.Projects) {
		item(Route{Project, pr.ID}, "●", pr.Name, c.Styles.Project(pr.Color))
	}
	kinds(NewProject)
	p.add("", c.Styles.Muted.Render("LIBRARY"))
	kinds(Tags, Daily, Archived)
	return p
}

// Main draws the screen for r.
func Main(c Context, r Route) Page {
	switch r.Kind {
	case Overview:
		return overview(c)
	case Project:
		if p, ok := findProject(c.Projects, r.ProjectID); ok {
			return projectPage(c, p)
		}
		return Page{Title: "Project", Lines: []string{"", c.Styles.Muted.Render("This project no longer exists.")}}
	default:
		return plannedPage(c, r.Kind)
	}
}

func overview(c Context) Page {
	st := c.Styles
	p := Page{Title: "Overview"}
	p.add("", st.Strong.Render(c.Workspace.Name))
	if !c.Loaded {
		p.add(st.Muted.Render("Loading…"))
		return p
	}
	ps := unarchived(c.Projects)
	if len(ps) == 0 {
		p.add(st.Muted.Render("No projects yet"), "")
		p.add(wrapped(st.Text, "Projects hold related work together. Create the first one to get started.", c.Width)...)
		p.add("", st.Accent.Render("n")+" "+st.Text.Render("Create a project"),
			st.Accent.Render("?")+" "+st.Text.Render("See all shortcuts"))
		return p
	}
	p.add(st.Muted.Render(tally(ps)), "", st.Muted.Render("PROJECTS"))
	selected := Page{Items: projectItems(ps)}.Selected(c.Selected)
	for i, pr := range ps {
		p.Items = append(p.Items, Item{len(p.Lines), Route{Project, pr.ID}})
		p.add(components.Row(st,
			[]components.Segment{{Text: "● ", Style: st.Project(pr.Color)}, {Text: pr.Name, Style: st.Text}},
			components.Segment{Text: pr.Status.Label(), Style: statusStyle(st, pr.Status)},
			c.Width, i == selected, c.Focused))
	}
	return p
}

func projectItems(ps []project.Project) []Item {
	items := make([]Item, len(ps))
	for i, p := range ps {
		items[i].Route = Route{Project, p.ID}
	}
	return items
}

func tally(ps []project.Project) string {
	counts := map[project.Status]int{}
	for _, p := range ps {
		counts[p.Status]++
	}
	var parts []string
	for _, s := range []project.Status{project.Active, project.Planning, project.OnHold, project.Completed} {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], strings.ToLower(s.Label())))
		}
	}
	return strings.Join(parts, " · ")
}

func projectPage(c Context, pr project.Project) Page {
	st := c.Styles
	p := Page{Title: pr.Name}
	p.add("")
	p.add(wrapped(st.Strong, pr.Name, c.Width)...)
	p.add(statusStyle(st, pr.Status).Render(pr.Status.Label()), "")
	if pr.Description == "" {
		p.add(st.Muted.Render("No description"))
	} else {
		p.add(wrapped(st.Text, pr.Description, c.Width)...)
	}
	p.add("")
	p.add(wrapped(st.Muted, "Sections, tasks and editing arrive in M2, notes in M3.", c.Width)...)
	return p
}

func plannedPage(c Context, k Kind) Page {
	st, plan := c.Styles, plans[k]
	p := Page{Title: labels[k].name}
	p.add("", st.Strong.Render(labels[k].name), st.Warning.Render("Not built yet"), "")
	p.add(wrapped(st.Text, plan.summary, c.Width)...)
	p.add("")
	p.add(wrapped(st.Muted, "Planned for "+plan.milestone+".", c.Width)...)
	return p
}

// Details draws the contextual panel for the screen r.
func Details(c Context, r Route) Page {
	target := r
	if r.Kind == Overview {
		if ps := unarchived(c.Projects); len(ps) > 0 {
			items := projectItems(ps)
			target = items[Page{Items: items}.Selected(c.Selected)].Route
		}
	}
	if pr, ok := findProject(c.Projects, target.ProjectID); ok {
		return projectDetails(c, pr)
	}
	p := Page{Title: "Workspace"}
	p.add("")
	p.field(c, "Name", c.Workspace.Name)
	p.field(c, "Created", c.when(c.Workspace.CreatedAt))
	p.field(c, "Database", c.DatabasePath)
	return p
}

func projectDetails(c Context, pr project.Project) Page {
	p := Page{Title: "Project"}
	p.add("")
	p.field(c, "Name", pr.Name)
	p.field(c, "Slug", pr.Slug)
	p.field(c, "Status", pr.Status.Label())
	p.field(c, "Priority", pr.Priority.String())
	p.field(c, "Start", day(pr.StartDate))
	p.field(c, "Due", day(pr.DueDate))
	p.field(c, "Created", c.when(pr.CreatedAt))
	p.field(c, "Updated", c.when(pr.UpdatedAt))
	return p
}

// field adds a label and value, on one line when they fit.
func (p *Page) field(c Context, name, value string) {
	const labelWidth = 10
	st := c.Styles
	if lipgloss.Width(value) <= c.Width-labelWidth {
		p.add(st.Muted.Render(components.Fit(name, labelWidth)) + st.Text.Render(value))
		return
	}
	p.add(st.Muted.Render(name))
	p.add(wrapped(st.Text, value, c.Width)...)
}

func (c Context) when(t time.Time) string { return t.In(c.Location).Format("2 Jan 2006 15:04") }

func day(d *domain.Date) string {
	if d == nil {
		return "Not set"
	}
	return d.String()
}

func wrapped(style lipgloss.Style, text string, width int) []string {
	lines := components.Wrap(text, width)
	for i := range lines {
		lines[i] = style.Render(lines[i])
	}
	return lines
}

func statusStyle(st styles.Styles, s project.Status) lipgloss.Style {
	switch s {
	case project.Active:
		return st.Accent
	case project.OnHold:
		return st.Warning
	case project.Completed:
		return st.Success
	default:
		return st.Muted
	}
}
