package screens

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bugloper/terminote/internal/application/dashboard"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/styles"
)

type label struct{ icon, name string }

var labels = map[Kind]label{
	Overview:   {"◆", "Overview"},
	Today:      {"●", "Today"},
	Tasks:      {"✓", "All Tasks"},
	Notes:      {"≡", "All Notes"},
	Calendar:   {"▦", "Calendar"},
	NewProject: {"+", "New project"},
	Tags:       {"#", "Tags"},
	Daily:      {"◷", "Daily Notes"},
	Archived:   {"▣", "Archived"},
	Settings:   {"*", "Settings"},
}

// Sidebar lists every destination. current marks the open screen.
func Sidebar(c Context, current Route) Page {
	p := Page{Title: "TermiNote"}
	item := func(r Route, icon, name string, count int, iconStyle lipgloss.Style) {
		p.row(c, r, func() []components.Segment {
			style := c.Styles.Text
			if r == current {
				style = c.Styles.Strong
			}
			return []components.Segment{{Text: icon + " ", Style: iconStyle}, {Text: name, Style: style}}
		}, func() []components.Segment {
			if count == 0 {
				return nil
			}
			return []components.Segment{{Text: fmt.Sprint(count), Style: c.Styles.Muted}}
		})
	}
	counts, open := map[Kind]int{}, map[string]int{}
	for _, t := range c.Data.LiveTasks() {
		if t.Open() {
			counts[Tasks]++
			open[t.ProjectID]++
		}
		if task.ViewToday.Match(t, c.today()) {
			counts[Today]++
		}
	}
	counts[Notes], counts[Tags] = len(c.Data.LiveNotes()), len(c.Data.Tags)
	kinds := func(ks ...Kind) {
		for _, k := range ks {
			item(Route{Kind: k}, labels[k].icon, labels[k].name, counts[k], c.Styles.Muted)
		}
	}
	p.heading(c, "Workspace")
	kinds(Overview, Today, Tasks, Notes, Calendar)
	p.heading(c, "Projects")
	for _, pr := range c.Data.LiveProjects() {
		item(Route{Project, pr.ID}, "●", pr.Name, open[pr.ID], c.Styles.Project(pr.Color))
	}
	kinds(NewProject)
	p.heading(c, "Library")
	kinds(Tags, Daily, Archived, Settings)
	return p
}

// Main draws the screen for r. Notes are drawn by the editor instead.
func Main(c Context, r Route) Page {
	switch r.Kind {
	case Overview:
		return overview(c)
	case Today:
		return today(c)
	case Tasks:
		return allTasks(c)
	case Notes:
		return allNotes(c)
	case Calendar:
		return calendar(c)
	case Tags:
		return allTags(c)
	case Tag:
		return tagPage(c, r.ID)
	case Daily:
		return daily(c)
	case Day:
		return dayPage(c, r.ID)
	case Archived:
		return archived(c)
	case Settings:
		return settings(c)
	case Project:
		if p, ok := c.Data.Project(r.ID); ok {
			return projectPage(c, p)
		}
	case Task:
		if t, ok := c.Data.Task(r.ID); ok {
			return taskPage(c, t)
		}
	}
	p := Page{Title: "Not found"}
	p.empty(c, "This item no longer exists.", "esc Go back")
	return p
}

const dashboardRows = 5

func overview(c Context) Page {
	st := c.Styles
	p := Page{Title: "Overview"}
	p.text(st.Strong.Render(c.Workspace.Name) + st.Muted.Render("  "+c.Now.Format("Monday, 2 January 2006")))
	if !c.Loaded {
		p.empty(c, "")
		return p
	}
	if len(c.Data.Projects)+len(c.Data.Tasks)+len(c.Data.Notes) == 0 {
		p.empty(c, "Welcome. Everything you write stays in one file on this computer. Create something to get started.",
			"P New project", "T New task", "N New note", "D Today's daily note", "ctrl+p All commands", "? Keyboard shortcuts")
		return p
	}
	s := dashboard.Summarise(c.Data, c.today(), c.Now.Location())
	week := 0
	for _, n := range s.History[dashboard.Days-7:] {
		week += n
	}
	stats := st.Text.Render(fmt.Sprintf("%d open", s.Open))
	if n := len(s.Overdue); n > 0 {
		stats += st.Muted.Render(" · ") + st.Danger.Render(fmt.Sprintf("%d overdue", n))
	}
	stats += st.Muted.Render(" · ") + st.Text.Render(fmt.Sprintf("%d done in 7 days", week))
	p.text(stats)
	if c.Width >= 60 {
		p.text(components.Sparkline(st, s.History[:]) + st.Muted.Render(fmt.Sprintf(" completed, last %d days", dashboard.Days)))
	}
	more := func(n int) {
		if n > dashboardRows {
			p.text(st.Muted.Render(fmt.Sprintf("    %d more", n-dashboardRows)))
		}
	}
	tasks := func(title string, ts []task.Task) {
		if len(ts) == 0 {
			return
		}
		p.heading(c, title)
		for _, t := range ts[:min(dashboardRows, len(ts))] {
			p.task(c, task.Node{Task: t}, true)
		}
		more(len(ts))
	}
	tasks("Overdue", s.Overdue)
	tasks("Today", s.Today)
	tasks("Next 7 days", s.Upcoming)
	if len(s.Projects) > 0 {
		p.heading(c, "Projects")
		for _, pp := range s.Projects {
			p.project(c, pp)
		}
	}
	if len(s.Notes) > 0 {
		p.heading(c, "Recent notes")
		for _, n := range s.Notes[:min(dashboardRows, len(s.Notes))] {
			p.note(c, n)
		}
	}
	tasks("Recently completed", s.Completed)
	return p
}

func (p *Page) project(c Context, pp dashboard.ProjectProgress) {
	p.row(c, Route{Project, pp.Project.ID}, func() []components.Segment {
		return []components.Segment{{Text: "● ", Style: c.Styles.Project(pp.Project.Color)}, {Text: pp.Project.Name, Style: c.Styles.Text}}
	}, func() []components.Segment {
		const width = 10
		filled := 0
		if pp.Total > 0 {
			filled = pp.Done * width / pp.Total
		}
		return []components.Segment{
			{Text: strings.Repeat("█", filled) + strings.Repeat("░", width-filled), Style: c.Styles.Success},
			{Text: fmt.Sprintf("%5s", fmt.Sprintf("%d/%d", pp.Done, pp.Total)), Style: c.Styles.Muted},
			{Text: components.Fit(pp.Project.Status.Label(), 9), Style: projectStatusStyle(c.Styles, pp.Project.Status)},
		}
	})
}

func (p *Page) note(c Context, n note.Note) {
	p.row(c, Route{Note, n.ID}, func() []components.Segment {
		icon := "≡ "
		if n.DailyDate != nil {
			icon = "◷ "
		}
		return []components.Segment{{Text: icon, Style: c.Styles.Muted}, {Text: n.Title, Style: c.Styles.Text}}
	}, func() []components.Segment {
		pr, _ := c.Data.Project(n.ProjectID)
		return []components.Segment{
			{Text: tagText(n.Tags), Style: c.Styles.Accent},
			{Text: pr.Name, Style: c.Styles.Project(pr.Color)},
			{Text: ago(c, n), Style: c.Styles.Muted},
		}
	})
}

func ago(c Context, n note.Note) string {
	t := n.UpdatedAt.In(c.Now.Location())
	switch d := domain.DateOf(t).DaysUntil(c.today()); {
	case d == 0:
		return t.Format("15:04")
	case d == 1:
		return "yesterday"
	case t.Year() == c.Now.Year():
		return t.Format("2 Jan")
	default:
		return t.Format("Jan 2006")
	}
}

func tagText(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return "#" + strings.Join(tags, " #")
}

// task adds a task row; showProject names its project on the right.
func (p *Page) task(c Context, n task.Node, showProject bool) {
	t := n.Task
	p.row(c, Route{Task, t.ID}, func() []components.Segment {
		title := c.Styles.Text
		if !t.Open() {
			title = c.Styles.Muted.Strikethrough(true)
		}
		mark := ""
		if c.Marked[t.ID] {
			mark = "+ "
		}
		icon, iconStyle := statusIcon(c.Styles, t.Status)
		left := []components.Segment{
			{Text: strings.Repeat("  ", min(n.Depth, 8)), Style: c.Styles.Text}, {Text: mark, Style: c.Styles.Warning},
			{Text: icon + " ", Style: iconStyle}, {Text: t.Title, Style: title},
		}
		return left
	}, func() []components.Segment {
		var right []components.Segment
		if n.Children > 0 {
			right = append(right, components.Segment{Text: fmt.Sprintf("%d/%d", n.DoneChildren, n.Children), Style: c.Styles.Muted})
		}
		right = append(right, components.Segment{Text: tagText(t.Tags), Style: c.Styles.Accent})
		if pr, ok := c.Data.Project(t.ProjectID); ok && showProject {
			right = append(right, components.Segment{Text: pr.Name, Style: c.Styles.Project(pr.Color)})
		}
		due, dueStyle := dueText(c, t)
		priority := priorityIcon(t.Priority)
		if c.Width >= 50 { // room for proper columns
			due, priority = fmt.Sprintf("%8s", due), fmt.Sprintf("%3s", priority)
		}
		return append(right, components.Segment{Text: due, Style: dueStyle},
			components.Segment{Text: priority, Style: priorityStyle(c.Styles, t.Priority)})
	})
}

func statusIcon(st styles.Styles, s task.Status) (string, lipgloss.Style) {
	switch s {
	case task.InProgress:
		return "◐", st.Warning
	case task.Done:
		return "✓", st.Success
	case task.Cancelled:
		return "✕", st.Muted
	default:
		return "○", st.Muted
	}
}

func priorityIcon(p domain.Priority) string {
	return [...]string{"", "  ·", "  !", " !!", "!!!"}[p]
}

func priorityStyle(st styles.Styles, p domain.Priority) lipgloss.Style {
	return [...]lipgloss.Style{st.Muted, st.Muted, st.Accent, st.Warning, st.Danger}[p]
}

func dueText(c Context, t task.Task) (string, lipgloss.Style) {
	if t.Status == task.Done {
		return t.CompletedAt.In(c.Now.Location()).Format("2 Jan"), c.Styles.Muted
	}
	if t.DueDate == nil {
		return "", c.Styles.Muted
	}
	text, style := relative(c, *t.DueDate), c.Styles.Muted
	switch days := c.today().DaysUntil(*t.DueDate); {
	case !t.Open():
	case days < 0:
		style = c.Styles.Danger
	case days <= 1:
		style = c.Styles.Warning
	}
	return text, style
}

func relative(c Context, d domain.Date) string {
	switch days := c.today().DaysUntil(d); {
	case days < 0:
		return fmt.Sprintf("%dd late", -days)
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days < 7:
		return d.Time().Format("Mon")
	case d.Year == c.Now.Year():
		return d.Time().Format("2 Jan")
	default:
		return d.Time().Format("2 Jan 2006")
	}
}

func projectStatusStyle(st styles.Styles, s project.Status) lipgloss.Style {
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

func (p *Page) tree(c Context, shown []task.Task, showProject bool) {
	for _, n := range task.Tree(shown, c.Data.Tasks) {
		p.task(c, n, showProject)
	}
}

func (p *Page) filterLine(c Context) {
	if c.Filter != "" {
		p.text(c.Styles.Warning.Render("Filter: ") + c.Styles.Text.Render(c.Filter) + c.Styles.Muted.Render("  esc to clear"))
	}
}

func today(c Context) Page {
	p := Page{Title: "Today"}
	d := c.today()
	p.text(c.Styles.Strong.Render(c.Now.Format("Monday, 2 January")))
	overdue := c.Data.FilterTasks(task.ViewOverdue, task.Filter{}, d)
	due := slices.DeleteFunc(c.Data.FilterTasks(task.ViewToday, task.Filter{}, d), func(t task.Task) bool { return t.Overdue(d) })
	task.SortDue.Apply(overdue)
	task.SortPriority.Apply(due)
	if len(overdue) > 0 {
		p.heading(c, "Overdue")
		p.tree(c, overdue, true)
	}
	if len(due) > 0 {
		p.heading(c, "Due or starting today")
		p.tree(c, due, true)
	}
	if len(overdue)+len(due) == 0 {
		p.empty(c, "Nothing is due today.", "n New task for today")
	}
	p.heading(c, "Journal")
	p.dailyRow(c, d)
	return p
}

func (p *Page) dailyRow(c Context, d domain.Date) {
	hint := "enter to create"
	for _, n := range c.Data.Notes {
		if n.DailyDate != nil && *n.DailyDate == d {
			hint = ago(c, n)
		}
	}
	p.simple(c, Route{OpenDaily, d.String()}, "◷", "Daily note for "+d.Time().Format("2 January"), hint, c.Styles.Accent)
}

func allTasks(c Context) Page {
	p := Page{Title: "Tasks"}
	var tabs []string
	for _, v := range task.Views {
		name := strings.ToUpper(string(v[:1])) + string(v[1:])
		if v == c.TaskView {
			tabs = append(tabs, c.Styles.Accent.Bold(true).Underline(true).Render(name))
		} else if c.Width >= 66 {
			tabs = append(tabs, c.Styles.Muted.Render(name))
		}
	}
	p.text(strings.Join(tabs, "  "))
	p.text(c.Styles.Muted.Render("v view  o sort: " + string(c.TaskSort) + "  f filter"))
	p.filterLine(c)
	f, err := task.ParseFilter(c.Filter)
	if err != nil {
		p.text("", c.Styles.Danger.Render(err.Error()))
		return p
	}
	shown := c.Data.FilterTasks(c.TaskView, f, c.today())
	c.TaskSort.Apply(shown)
	if len(shown) == 0 {
		if c.Filter != "" {
			p.empty(c, "No tasks match this filter.", "esc Clear the filter")
		} else {
			p.empty(c, "No tasks in this view.", "n New task")
		}
		return p
	}
	group := func(name string, keep func(task.Task) bool, showProject bool) {
		var ts []task.Task
		for _, t := range shown {
			if keep(t) {
				ts = append(ts, t)
			}
		}
		if len(ts) > 0 {
			p.heading(c, name)
			p.tree(c, ts, showProject)
		}
	}
	switch c.TaskView {
	case task.ViewByProject:
		for _, pr := range c.Data.LiveProjects() {
			group(pr.Name, func(t task.Task) bool { return t.ProjectID == pr.ID }, false)
		}
		group("No project", func(t task.Task) bool { return t.ProjectID == "" }, false)
	case task.ViewByPriority:
		for pri := domain.PriorityUrgent; pri >= domain.PriorityNone; pri-- {
			group(pri.String(), func(t task.Task) bool { return t.Priority == pri }, true)
		}
	default:
		p.text("")
		p.tree(c, shown, true)
	}
	return p
}

func projectPage(c Context, pr project.Project) Page {
	st := c.Styles
	p := Page{Title: pr.Name}
	p.row(c, Route{Project, pr.ID}, func() []components.Segment {
		return []components.Segment{{Text: "● ", Style: st.Project(pr.Color)}, {Text: pr.Name, Style: st.Strong}}
	}, func() []components.Segment {
		return []components.Segment{{Text: pr.Status.Label(), Style: projectStatusStyle(st, pr.Status)}}
	})
	if pr.Description != "" {
		p.wrapped(c, st.Text, pr.Description)
	}
	all := c.Data.ProjectTasks(pr.ID)
	done, total := task.Progress(all)
	if total > 0 {
		p.text(components.Bar(st, done, total, max(4, min(30, c.Width-12))))
	}
	p.filterLine(c)
	f, err := task.ParseFilter(c.Filter)
	if err != nil {
		p.text("", st.Danger.Render(err.Error()))
		return p
	}
	var shown []task.Task
	for _, t := range all {
		if f.Match(t, pr.Slug) {
			shown = append(shown, t)
		}
	}
	c.TaskSort.Apply(shown)
	nodes := task.Tree(shown, c.Data.Tasks)
	// A whole subtree belongs to the section of its root.
	bySection := map[string][]task.Node{}
	section := ""
	for _, n := range nodes {
		if n.Depth == 0 {
			section = n.Task.SectionID
		}
		bySection[section] = append(bySection[section], n)
	}
	sections := c.Data.ProjectSections(pr.ID)
	if len(bySection[""]) > 0 || len(sections) == 0 {
		p.heading(c, "Tasks")
		for _, n := range bySection[""] {
			p.task(c, n, false)
		}
		if len(all) == 0 {
			p.text(st.Muted.Render("No tasks yet"), "", st.Accent.Render("n")+" New task   "+st.Accent.Render("S")+" New section   "+st.Accent.Render("M")+" New milestone")
		}
	}
	for _, s := range sections {
		p.text("")
		p.row(c, Route{Section, s.ID}, func() []components.Segment {
			return []components.Segment{{Text: strings.ToUpper(s.Name), Style: st.Muted.Bold(true)}}
		}, func() []components.Segment {
			return []components.Segment{{Text: fmt.Sprint(len(bySection[s.ID])), Style: st.Muted}}
		})
		for _, n := range bySection[s.ID] {
			p.task(c, n, false)
		}
	}
	if ms := c.Data.ProjectMilestones(pr.ID); len(ms) > 0 {
		p.heading(c, "Milestones")
		for _, m := range ms {
			p.row(c, Route{Milestone, m.ID}, func() []components.Segment {
				icon, style := "◇", st.Muted
				if m.CompletedAt != nil {
					icon, style = "◆", st.Success
				}
				return []components.Segment{{Text: icon + " ", Style: style}, {Text: m.Name, Style: st.Text}}
			}, func() []components.Segment {
				var ts []task.Task
				for _, t := range all {
					if t.MilestoneID == m.ID {
						ts = append(ts, t)
					}
				}
				d, n := task.Progress(ts)
				right := []components.Segment{{Text: fmt.Sprintf("%d/%d", d, n), Style: st.Muted}}
				if m.DueDate != nil {
					style := st.Muted
					if m.CompletedAt == nil && m.DueDate.Compare(c.today()) < 0 {
						style = st.Danger
					}
					right = append(right, components.Segment{Text: relative(c, *m.DueDate), Style: style})
				}
				return right
			})
		}
	}
	if ns := c.Data.ProjectNotes(pr.ID); len(ns) > 0 {
		p.heading(c, "Notes")
		for _, n := range ns {
			p.note(c, n)
		}
	}
	return p
}

func taskPage(c Context, t task.Task) Page {
	p := Page{Title: "Task"}
	all := map[string]bool{t.ID: true}
	family := []task.Task{t}
	for i := 0; i < len(family); i++ { // breadth first through the subtasks
		for _, s := range c.Data.Tasks {
			if s.ParentID == family[i].ID && !all[s.ID] {
				all[s.ID] = true
				family = append(family, s)
			}
		}
	}
	task.SortManual.Apply(family)
	nodes := task.Tree(family, c.Data.Tasks)
	p.task(c, nodes[0], true)
	if t.Description != "" {
		p.text("")
		p.wrapped(c, c.Styles.Text, t.Description)
	}
	p.heading(c, "Subtasks")
	if len(nodes) == 1 {
		p.text(c.Styles.Accent.Render("a") + c.Styles.Muted.Render(" Add a subtask"))
	}
	for _, n := range nodes[1:] {
		n.Depth--
		p.task(c, n, false)
	}
	return p
}

func allNotes(c Context) Page {
	p := Page{Title: "Notes"}
	p.filterLine(c)
	var shown []note.Note
	for _, n := range c.Data.LiveNotes() {
		if matchWords(c.Filter, n.Title, n.Tags) {
			shown = append(shown, n)
		}
	}
	switch {
	case len(shown) > 0:
		p.text(c.Styles.Muted.Render(Plural(len(shown), "note")+", latest change first  f filter"), "")
		for _, n := range shown {
			p.note(c, n)
		}
	case c.Filter != "":
		p.empty(c, "No notes match this filter.", "esc Clear the filter")
	default:
		p.empty(c, "No notes yet.", "n New note", "D Today's daily note")
	}
	return p
}

func allTags(c Context) Page {
	p := Page{Title: "Tags"}
	if len(c.Data.Tags) == 0 {
		p.empty(c, "No tags yet. Add tags when you edit a task or a note.")
	}
	for _, t := range c.Data.Tags {
		notes, tasks := c.Data.TagUse(t.Name)
		p.simple(c, Route{Tag, t.ID}, "#", t.Name, Plural(notes, "note")+"  "+Plural(tasks, "task"), c.Styles.Accent)
	}
	return p
}

func tagName(c Context, id string) string {
	for _, t := range c.Data.Tags {
		if t.ID == id {
			return t.Name
		}
	}
	return ""
}

func tagPage(c Context, id string) Page {
	name := tagName(c, id)
	p := Page{Title: "#" + name}
	notes, tasks := c.Data.TaggedNotes(name), c.Data.TaggedTasks(name)
	if name == "" || len(notes)+len(tasks) == 0 {
		p.empty(c, "Nothing uses this tag.", "esc Go back")
		return p
	}
	if len(tasks) > 0 {
		p.heading(c, "Tasks")
		p.tree(c, tasks, true)
	}
	if len(notes) > 0 {
		p.heading(c, "Notes")
		for _, n := range notes {
			p.note(c, n)
		}
	}
	return p
}

func daily(c Context) Page {
	p := Page{Title: "Daily Notes"}
	p.dailyRow(c, c.today())
	var past []note.Note
	for _, n := range c.Data.LiveNotes() {
		if n.DailyDate != nil && *n.DailyDate != c.today() {
			past = append(past, n)
		}
	}
	slices.SortFunc(past, func(a, b note.Note) int { return b.DailyDate.Compare(*a.DailyDate) })
	month := ""
	for _, n := range past {
		t := n.DailyDate.Time()
		if m := t.Format("January 2006"); m != month {
			month = m
			p.heading(c, m)
		}
		p.simple(c, Route{Note, n.ID}, "◷", t.Format("Mon 2 January"), "", c.Styles.Muted)
	}
	return p
}

func archived(c Context) Page {
	p := Page{Title: "Archived"}
	for _, pr := range c.Data.Projects {
		if pr.Status == project.Archived {
			p.simple(c, Route{Project, pr.ID}, "●", pr.Name, pr.ArchivedAt.In(c.Now.Location()).Format("2 Jan 2006"), c.Styles.Project(pr.Color))
		}
	}
	for _, n := range c.Data.Notes {
		if n.ArchivedAt != nil {
			p.simple(c, Route{Note, n.ID}, "≡", n.Title, n.ArchivedAt.In(c.Now.Location()).Format("2 Jan 2006"), c.Styles.Muted)
		}
	}
	if len(p.Lines) == 0 {
		p.empty(c, "Nothing is archived. Press A on a project or note to archive it.")
	} else {
		p.text("", c.Styles.Accent.Render("A")+c.Styles.Muted.Render(" Restore"))
	}
	return p
}

// Choice is a setting that can be changed from the settings screen.
type Choice struct {
	Key, Label string
	Values     []string
	Current    func(config.Config) string
}

var onOff = []string{"true", "false"}

// Choices lists the adjustable settings.
var Choices = []Choice{
	{"theme", "Theme", config.Themes, func(c config.Config) string { return c.Theme }},
	{"default_view", "Start screen", config.Views, func(c config.Config) string { return c.DefaultView }},
	{"week_start", "Week starts on", config.WeekStarts, func(c config.Config) string { return c.WeekStart }},
	{"mouse", "Mouse", onOff, func(c config.Config) string { return fmt.Sprint(c.Mouse) }},
	{"editor.mode", "Open notes in", config.EditorModes, func(c config.Config) string { return c.Editor.Mode }},
	{"editor.autosave", "Autosave", onOff, func(c config.Config) string { return fmt.Sprint(c.Editor.Autosave) }},
	{"editor.vim", "Vim keys", onOff, func(c config.Config) string { return fmt.Sprint(c.Editor.Vim) }},
	{"backup.automatic", "Daily backup", onOff, func(c config.Config) string { return fmt.Sprint(c.Backup.Automatic) }},
}

func settings(c Context) Page {
	p := Page{Title: "Settings"}
	p.text(c.Styles.Muted.Render("enter changes a setting"), "")
	for _, ch := range Choices {
		v := ch.Current(c.Config)
		switch v {
		case "true":
			v = "on"
		case "false":
			v = "off"
		}
		p.simple(c, Route{Setting, ch.Key}, " ", ch.Label, v, c.Styles.Muted)
	}
	p.heading(c, "Edit in the file")
	p.field(c, "Time zone", c.Config.Timezone, c.Styles.Text)
	p.field(c, "Autosave", c.Config.Editor.AutosaveInterval.String()+" after typing", c.Styles.Text)
	p.field(c, "Backups", fmt.Sprintf("%s (keeps %d)", c.Config.Backup.Directory, c.Config.Backup.Keep), c.Styles.Text)
	p.field(c, "Database", c.Config.Database.Path, c.Styles.Text)
	p.field(c, "This file", c.Config.Path(), c.Styles.Text)
	return p
}
