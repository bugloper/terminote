package screens

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/milestone"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
)

// NoteText is the content of the open note, which snapshots leave out.
type NoteText struct {
	ID           string
	Words, Chars int
}

// Details draws the contextual panel for the selected thing.
func Details(c Context, target Route, open NoteText) Page {
	switch target.Kind {
	case Project:
		if p, ok := c.Data.Project(target.ID); ok {
			return projectDetails(c, p)
		}
	case Task:
		if t, ok := c.Data.Task(target.ID); ok {
			return taskDetails(c, t)
		}
	case Note:
		if n, ok := c.Data.Note(target.ID); ok {
			return noteDetails(c, n, open)
		}
	case Milestone:
		for _, m := range c.Data.Milestones {
			if m.ID == target.ID {
				return milestoneDetails(c, m)
			}
		}
	}
	p := Page{Title: "Workspace"}
	p.field(c, "Name", c.Workspace.Name, c.Styles.Text)
	p.field(c, "Projects", fmt.Sprint(len(c.Data.LiveProjects())), c.Styles.Text)
	p.field(c, "Notes", fmt.Sprint(len(c.Data.LiveNotes())), c.Styles.Text)
	deadlines(c, &p, c.Data.LiveTasks())
	return p
}

// deadlines lists the next open due dates.
func deadlines(c Context, p *Page, ts []task.Task) {
	var due []task.Task
	for _, t := range ts {
		if t.Open() && t.DueDate != nil {
			due = append(due, t)
		}
	}
	if len(due) == 0 {
		return
	}
	task.SortDue.Apply(due)
	p.heading(c, "Next deadlines")
	for _, t := range due[:min(6, len(due))] {
		p.task(c, task.Node{Task: t}, false)
	}
}

func projectDetails(c Context, pr project.Project) Page {
	st := c.Styles
	p := Page{Title: "Project"}
	p.field(c, "Name", pr.Name, st.Strong)
	p.field(c, "Status", pr.Status.Label(), projectStatusStyle(st, pr.Status))
	p.field(c, "Priority", pr.Priority.String(), priorityStyle(st, pr.Priority))
	p.field(c, "Start", day(pr.StartDate), st.Text)
	p.field(c, "Due", day(pr.DueDate), st.Text)
	done, total := task.Progress(c.Data.ProjectTasks(pr.ID))
	p.field(c, "Tasks", fmt.Sprintf("%d of %d done", done, total), st.Text)
	p.field(c, "Notes", fmt.Sprint(len(c.Data.ProjectNotes(pr.ID))), st.Text)
	p.field(c, "Slug", pr.Slug, st.Text)
	p.field(c, "Created", c.when(pr.CreatedAt), st.Text)
	p.field(c, "Updated", c.when(pr.UpdatedAt), st.Text)
	deadlines(c, &p, c.Data.ProjectTasks(pr.ID))
	return p
}

func taskDetails(c Context, t task.Task) Page {
	st := c.Styles
	p := Page{Title: "Task"}
	p.wrapped(c, st.Strong, t.Title)
	p.text("")
	_, style := statusIcon(st, t.Status)
	p.field(c, "Status", t.Status.Label(), style)
	p.field(c, "Priority", t.Priority.String(), priorityStyle(st, t.Priority))
	if t.StartDate != nil {
		p.field(c, "Start", t.StartDate.String(), st.Text)
	}
	if t.DueDate != nil {
		style := st.Text
		if t.Overdue(c.today()) {
			style = st.Danger
		}
		p.field(c, "Due", t.DueDate.String()+" ("+relative(c, *t.DueDate)+")", style)
	}
	if pr, ok := c.Data.Project(t.ProjectID); ok {
		p.field(c, "Project", pr.Name, st.Project(pr.Color))
	}
	for _, s := range c.Data.Sections {
		if s.ID == t.SectionID {
			p.field(c, "Section", s.Name, st.Text)
		}
	}
	for _, m := range c.Data.Milestones {
		if m.ID == t.MilestoneID {
			p.field(c, "Milestone", m.Name, st.Text)
		}
	}
	p.field(c, "Tags", tagText(t.Tags), st.Accent)
	if parent, ok := c.Data.Task(t.ParentID); ok {
		p.field(c, "Parent", parent.Title, st.Text)
	}
	if t.CompletedAt != nil {
		p.field(c, "Completed", c.when(*t.CompletedAt), st.Text)
	}
	p.field(c, "Created", c.when(t.CreatedAt), st.Text)
	if t.Description != "" {
		p.heading(c, "Description")
		p.wrapped(c, st.Text, t.Description)
	}
	return p
}

func milestoneDetails(c Context, m milestone.Milestone) Page {
	p := Page{Title: "Milestone"}
	p.wrapped(c, c.Styles.Strong, m.Name)
	p.text("")
	p.field(c, "Due", day(m.DueDate), c.Styles.Text)
	if m.CompletedAt != nil {
		p.field(c, "Reached", c.when(*m.CompletedAt), c.Styles.Success)
	}
	if m.Description != "" {
		p.wrapped(c, c.Styles.Text, m.Description)
	}
	p.heading(c, "Tasks")
	var ts []task.Task
	for _, t := range c.Data.Tasks {
		if t.MilestoneID == m.ID {
			ts = append(ts, t)
		}
	}
	p.tree(c, ts, false)
	if len(ts) == 0 {
		p.text(c.Styles.Muted.Render("None assigned"))
	}
	return p
}

func noteDetails(c Context, n note.Note, open NoteText) Page {
	st := c.Styles
	p := Page{Title: "Note"}
	p.wrapped(c, st.Strong, n.Title)
	p.text("")
	if pr, ok := c.Data.Project(n.ProjectID); ok {
		p.field(c, "Project", pr.Name, st.Project(pr.Color))
	}
	p.field(c, "Tags", tagText(n.Tags), st.Accent)
	if open.ID == n.ID {
		p.field(c, "Length", fmt.Sprintf("%d words, %d chars", open.Words, open.Chars), st.Text)
	}
	p.field(c, "Created", c.when(n.CreatedAt), st.Text)
	p.field(c, "Updated", c.when(n.UpdatedAt), st.Text)
	if n.ArchivedAt != nil {
		p.field(c, "Archived", c.when(*n.ArchivedAt), st.Warning)
	}
	if d := n.DailyDate; d != nil {
		dayTasks(c, &p, *d)
	}
	// Each note is listed once, under the strongest reason, so that every
	// selectable row is distinct.
	listed := map[string]bool{n.ID: true}
	if links := c.Data.Outgoing(n.ID); len(links) > 0 {
		p.heading(c, "Links to")
		for _, l := range links {
			if to, ok := c.Data.Note(l.TargetID); ok && !listed[to.ID] {
				listed[to.ID] = true
				p.simple(c, Route{Note, to.ID}, "→", to.Title, "", st.Accent)
			} else if l.TargetID == "" {
				p.simple(c, Route{NewNote, l.TargetTitle}, "?", l.TargetTitle, "not created", st.Warning)
			}
		}
	}
	section := func(title, icon string, notes []note.Note) {
		notes = slices.DeleteFunc(slices.Clone(notes), func(x note.Note) bool { return listed[x.ID] })
		if len(notes) == 0 {
			return
		}
		p.heading(c, title)
		for _, x := range notes {
			listed[x.ID] = true
			p.simple(c, Route{Note, x.ID}, icon, x.Title, "", st.Accent)
		}
	}
	section("Linked from", "←", c.Data.Backlinks(n.ID))
	section("Related", "~", c.Data.Related(n.ID, 5))
	if as := c.Data.NoteAttachments(n.ID); len(as) > 0 {
		p.heading(c, "Attachments")
		for _, a := range as {
			p.text(st.Text.Render(a.Name) + st.Muted.Render("  "+Size(a.Size)))
		}
	}
	return p
}

// dayTasks shows the live tasks of a daily note's day. They are the same
// records as everywhere else, not copies.
func dayTasks(c Context, p *Page, d domain.Date) {
	due, seen := dueOn(c, d), map[string]bool{}
	if d == c.today() {
		due = c.Data.FilterTasks(task.ViewToday, task.Filter{}, d)
	}
	if len(due) > 0 {
		p.heading(c, "Tasks for this day")
	}
	for _, t := range due {
		seen[t.ID] = true
		p.task(c, task.Node{Task: t}, false)
	}
	done := slices.DeleteFunc(completedOn(c, d), func(t task.Task) bool { return seen[t.ID] })
	if len(done) > 0 {
		p.heading(c, "Completed this day")
	}
	for _, t := range done {
		p.task(c, task.Node{Task: t}, false)
	}
}

func day(d *domain.Date) string {
	if d == nil {
		return "Not set"
	}
	return d.String()
}

// Size formats a byte count.
func Size(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return strings.TrimSpace(fmt.Sprintf("%d B", n))
	}
}
