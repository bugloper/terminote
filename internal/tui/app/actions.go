package app

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/milestone"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/tag"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/tui/components"
	"github.com/bugloper/terminote/internal/tui/keymap"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
)

// onCommandKey handles the keys that work on every screen.
func (m *Model) onCommandKey(msg tea.KeyPressMsg) tea.Cmd {
	const all = 1 << 20
	switch {
	case key.Matches(msg, keymap.Quit):
		return m.quit()
	case key.Matches(msg, keymap.Help):
		m.help, m.helpScroll = true, 0
	case key.Matches(msg, keymap.Palette):
		return m.openPalette()
	case key.Matches(msg, keymap.Search):
		return m.openSearch()
	case key.Matches(msg, keymap.Refresh):
		return m.load()
	case key.Matches(msg, keymap.ToggleTheme):
		m.followTheme = false
		m.setTheme(!m.dark)
	case key.Matches(msg, keymap.ToggleSidebar):
		m.toggle(sidebar)
	case key.Matches(msg, keymap.ToggleDetails):
		m.toggle(details)
	case key.Matches(msg, keymap.NextPanel):
		m.cycleFocus(1, true)
	case key.Matches(msg, keymap.PrevPanel):
		m.cycleFocus(-1, true)
	case key.Matches(msg, keymap.Right):
		m.cycleFocus(1, false)
	case key.Matches(msg, keymap.Left):
		m.cycleFocus(-1, false)
	case key.Matches(msg, keymap.Down):
		m.move(m.focus, 1)
	case key.Matches(msg, keymap.Up):
		m.move(m.focus, -1)
	case key.Matches(msg, keymap.PageDown):
		m.move(m.focus, max(1, m.height-6))
	case key.Matches(msg, keymap.PageUp):
		m.move(m.focus, -max(1, m.height-6))
	case key.Matches(msg, keymap.Top):
		m.move(m.focus, -all)
	case key.Matches(msg, keymap.Bottom):
		m.move(m.focus, all)
	case key.Matches(msg, keymap.Open):
		return m.activate(m.focus)
	case key.Matches(msg, keymap.Back):
		switch {
		case len(m.marked) > 0:
			clear(m.marked)
		case m.filters[m.route] != "":
			delete(m.filters, m.route)
		default:
			return m.back()
		}
	case key.Matches(msg, keymap.New):
		return m.newHere()
	case key.Matches(msg, keymap.NewTask):
		m.taskForm(nil, "")
	case key.Matches(msg, keymap.NewNote):
		m.noteForm(nil)
	case key.Matches(msg, keymap.NewProject):
		m.projectForm(nil)
	case key.Matches(msg, keymap.NewSection):
		m.sectionForm(nil)
	case key.Matches(msg, keymap.NewMilestone):
		m.milestoneForm(nil)
	case key.Matches(msg, keymap.Daily):
		return m.openDaily(m.today().String())
	case key.Matches(msg, keymap.View):
		if m.route.Kind == screens.Tasks {
			m.taskView = after(task.Views, m.taskView)
		}
	case key.Matches(msg, keymap.Sort):
		if m.route.Kind == screens.Tasks || m.route.Kind == screens.Project {
			m.taskSort = after(task.Sorts, m.taskSort)
			m.say("Sorted by " + string(m.taskSort))
		}
	case key.Matches(msg, keymap.Filter):
		m.filterForm()
	default:
		return m.onItemKey(msg, m.target())
	}
	return nil
}

// after returns the element following v, wrapping around.
func after[T comparable](list []T, v T) T { return list[(slices.Index(list, v)+1)%len(list)] }

// onItemKey handles the keys that act on the selected thing.
func (m *Model) onItemKey(msg tea.KeyPressMsg, r screens.Route) tea.Cmd {
	t, isTask := m.data.Task(r.ID)
	isTask = isTask && r.Kind == screens.Task
	switch {
	case key.Matches(msg, keymap.Edit):
		m.edit(r)
	case key.Matches(msg, keymap.Delete):
		m.askDelete(r)
	case key.Matches(msg, keymap.Archive):
		return m.toggleArchived(r)
	case key.Matches(msg, keymap.Toggle) && r.Kind == screens.Milestone:
		return m.toggleMilestone(r.ID)
	case key.Matches(msg, keymap.Toggle) && r.Kind == screens.Setting:
		return m.nextSetting(r.ID)
	case key.Matches(msg, keymap.Toggle) && (isTask || len(m.marked) > 0):
		return m.toggleTasks(t)
	case key.Matches(msg, keymap.MoveDown), key.Matches(msg, keymap.MoveUp):
		return m.reorder(r, key.Matches(msg, keymap.MoveDown))
	case !isTask:
	case key.Matches(msg, keymap.Mark):
		if m.marked[t.ID] {
			delete(m.marked, t.ID)
		} else {
			m.marked[t.ID] = true
		}
		m.move(m.focus, 1)
	case key.Matches(msg, keymap.Subtask):
		m.taskForm(nil, t.ID)
	case key.Matches(msg, keymap.Status):
		next := after(task.Statuses, t.Status)
		return m.do(t.Title+": "+next.Label(), func(ctx context.Context) error { return m.opts.Tasks.SetStatus(ctx, next, t.ID) })
	case key.Matches(msg, keymap.Priority):
		next := (t.Priority + 1) % (domain.PriorityUrgent + 1)
		return m.do("Priority: "+next.String(), func(ctx context.Context) error {
			_, err := m.opts.Tasks.Edit(ctx, t.ID, func(t *task.Task) { t.Priority = next })
			return err
		})
	}
	return nil
}

// toggleTasks completes the marked tasks, or else the selected one. If they
// are all done already, it reopens them.
func (m *Model) toggleTasks(selected task.Task) tea.Cmd {
	var ids []string
	for id := range m.marked {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		ids = []string{selected.ID}
	}
	allDone := !slices.ContainsFunc(ids, func(id string) bool { t, _ := m.data.Task(id); return t.Status != task.Done })
	status, verb := task.Done, "Completed "
	if allDone {
		status, verb = task.Todo, "Reopened "
	}
	what := screens.Plural(len(ids), "task")
	if t, ok := m.data.Task(ids[0]); ok && len(ids) == 1 {
		what = t.Title
	}
	clear(m.marked)
	return m.do(verb+what, func(ctx context.Context) error { return m.opts.Tasks.SetStatus(ctx, status, ids...) })
}

func (m *Model) toggleMilestone(id string) tea.Cmd {
	return m.do("Milestone updated", func(ctx context.Context) error { return m.opts.Milestones.Toggle(ctx, id) })
}

func (m *Model) reorder(r screens.Route, down bool) tea.Cmd {
	delta := -1
	if down {
		delta = 1
	}
	switch r.Kind {
	case screens.Task:
		if m.taskSort != task.SortManual && (m.route.Kind == screens.Tasks || m.route.Kind == screens.Project) {
			m.fail("Reordering needs the manual sort order; press o to change it")
			return nil
		}
		return m.do("", func(ctx context.Context) error { return m.opts.Tasks.Move(ctx, r.ID, delta) })
	case screens.Section:
		return m.do("", func(ctx context.Context) error { return m.opts.Projects.MoveSection(ctx, r.ID, delta) })
	}
	return nil
}

func (m *Model) toggleArchived(r screens.Route) tea.Cmd {
	switch r.Kind {
	case screens.Project:
		if p, ok := m.data.Project(r.ID); ok {
			archive := p.Status != project.Archived
			return m.do(archiveVerb(archive)+p.Name, func(ctx context.Context) error {
				_, err := m.opts.Projects.SetArchived(ctx, p.ID, archive)
				return err
			})
		}
	case screens.Note:
		if n, ok := m.data.Note(r.ID); ok {
			archive := n.ArchivedAt == nil
			return m.do(archiveVerb(archive)+n.Title, func(ctx context.Context) error {
				_, err := m.opts.Notes.SetArchived(ctx, n.ID, archive)
				return err
			})
		}
	}
	return nil
}

func archiveVerb(archive bool) string {
	if archive {
		return "Archived "
	}
	return "Restored "
}

func (m *Model) askDelete(r screens.Route) {
	ask := func(text, notice string, action func(context.Context) error) {
		m.confirm = &confirmation{text, func() tea.Cmd {
			cmd := m.do(notice, action)
			if r == m.route { // its screen is about to be meaningless
				if m.doc != nil {
					delete(m.docs, m.doc.note.ID) // do not save it again
					m.doc = nil
				}
				return tea.Batch(cmd, m.back())
			}
			return cmd
		}}
	}
	switch r.Kind {
	case screens.Task:
		t, ok := m.data.Task(r.ID)
		if !ok {
			return
		}
		what := "“" + t.Title + "”"
		if n := m.countSubtasks(t.ID); n > 0 {
			what += " and " + screens.Plural(n, "subtask")
		}
		ask("Delete "+what+"?", "Deleted "+t.Title, func(ctx context.Context) error { return m.opts.Tasks.Delete(ctx, t.ID) })
	case screens.Note:
		n, ok := m.data.Note(r.ID)
		if !ok {
			return
		}
		what := "“" + n.Title + "”"
		if a := len(m.data.NoteAttachments(n.ID)); a > 0 {
			what += " and " + screens.Plural(a, "attachment")
		}
		ask("Delete "+what+"?", "Deleted "+n.Title, func(ctx context.Context) error { return m.opts.Notes.Delete(ctx, n.ID) })
	case screens.Section:
		ask("Delete this section? Its tasks stay in the project.", "Section deleted", func(ctx context.Context) error { return m.opts.Projects.DeleteSection(ctx, r.ID) })
	case screens.Milestone:
		ask("Delete this milestone? Its tasks stay in the project.", "Milestone deleted", func(ctx context.Context) error { return m.opts.Milestones.Delete(ctx, r.ID) })
	case screens.Tag:
		ask("Remove this tag from all notes and tasks?", "Tag deleted", func(ctx context.Context) error { return m.opts.Tags.Delete(ctx, r.ID) })
	case screens.Project:
		m.fail("Projects are archived rather than deleted; press A")
	}
}

func (m *Model) countSubtasks(id string) int {
	n := 0
	for _, t := range m.data.Tasks {
		if t.ParentID == id {
			n += 1 + m.countSubtasks(t.ID)
		}
	}
	return n
}

func (m *Model) nextSetting(name string) tea.Cmd {
	for _, ch := range screens.Choices {
		if ch.Key == name {
			value, path := after(ch.Values, ch.Current(m.cfg)), m.cfg.Path()
			return func() tea.Msg {
				cfg, err := config.Set(path, name, value)
				return messages.ConfigSaved{Config: cfg, Err: err}
			}
		}
	}
	return nil
}

// newHere creates whatever the current screen is about.
func (m *Model) newHere() tea.Cmd {
	switch m.route.Kind {
	case screens.Notes, screens.Note:
		m.noteForm(nil)
	case screens.Overview, screens.Archived:
		m.projectForm(nil)
	case screens.Daily:
		return m.openDaily(m.today().String())
	case screens.Task:
		m.taskForm(nil, m.route.ID)
	default:
		m.taskForm(nil, "")
	}
	return nil
}

func (m *Model) edit(r screens.Route) {
	switch r.Kind {
	case screens.Project:
		if p, ok := m.data.Project(r.ID); ok {
			m.projectForm(&p)
		}
	case screens.Task:
		if t, ok := m.data.Task(r.ID); ok {
			m.taskForm(&t, "")
		}
	case screens.Note:
		if n, ok := m.data.Note(r.ID); ok {
			m.noteForm(&n)
		}
	case screens.Section:
		for _, s := range m.data.Sections {
			if s.ID == r.ID {
				m.sectionForm(&s)
			}
		}
	case screens.Milestone:
		for _, x := range m.data.Milestones {
			if x.ID == r.ID {
				m.milestoneForm(&x)
			}
		}
	case screens.Tag:
		for _, t := range m.data.Tags {
			if t.ID == r.ID {
				m.openForm("Rename tag", []components.Field{{Key: "name", Label: "Name", Value: t.Name}},
					func(ctx context.Context, v values) (messages.Done, error) {
						return messages.Done{Notice: "Tag renamed"}, m.opts.Tags.Rename(ctx, t.ID, v["name"])
					})
			}
		}
	}
}

type values map[string]string

// openForm shows a form whose values are handed to save in the background. The
// form stays open, with its contents, until save succeeds.
func (m *Model) openForm(title string, fields []components.Field, save func(context.Context, values) (messages.Done, error)) {
	m.form = components.NewForm(title, fields...)
	m.submit = func(f *components.Form) tea.Cmd {
		v := values{}
		for _, fl := range fields {
			v[fl.Key] = f.Value(fl.Key)
		}
		f.Busy, f.Err = true, ""
		return m.doThen(func(ctx context.Context) messages.Done {
			done, err := save(ctx, v)
			done.Form, done.Err = true, err
			return done
		})
	}
}

func fixed(opts []components.Option) func(func(string) string) []components.Option {
	return func(func(string) string) []components.Option { return opts }
}

func priorityOptions() []components.Option {
	var out []components.Option
	for p := domain.PriorityNone; p <= domain.PriorityUrgent; p++ {
		out = append(out, components.Option{Value: p.String(), Label: p.String()})
	}
	return out
}

func (m *Model) projectOptions(current string) []components.Option {
	out := []components.Option{{Label: "None"}}
	for _, p := range m.data.Projects {
		if p.Status != project.Archived || p.ID == current {
			out = append(out, components.Option{Value: p.ID, Label: p.Name})
		}
	}
	return out
}

func dateValue(d *domain.Date) string {
	if d == nil {
		return ""
	}
	return d.String()
}

const dateHint = "YYYY-MM-DD, today, fri, +3"

// dates reads the start and due fields.
func (m *Model) dates(v values) (start, due *domain.Date, err error) {
	if start, err = domain.ParseDateInput("start date", v["start"], m.today()); err != nil {
		return nil, nil, err
	}
	due, err = domain.ParseDateInput("due date", v["due"], m.today())
	return start, due, err
}

func (m *Model) projectForm(p *project.Project) {
	title, cur := "Edit project", project.Project{Status: project.Active, Color: project.Colors[len(m.data.Projects)%len(project.Colors)]}
	if p == nil {
		title = "New project"
	} else {
		cur = *p
	}
	var colors, statuses []components.Option
	for _, c := range project.Colors {
		colors = append(colors, components.Option{Value: c, Label: strings.ToUpper(c[:1]) + c[1:]})
	}
	for _, s := range project.Statuses {
		if s != project.Archived || cur.Status == project.Archived {
			statuses = append(statuses, components.Option{Value: string(s), Label: s.Label()})
		}
	}
	m.openForm(title, []components.Field{
		{Key: "name", Label: "Name", Value: cur.Name},
		{Key: "description", Label: "Description", Value: cur.Description, Lines: 4},
		{Key: "status", Label: "Status", Value: string(cur.Status), Options: fixed(statuses)},
		{Key: "priority", Label: "Priority", Value: cur.Priority.String(), Options: fixed(priorityOptions())},
		{Key: "color", Label: "Color", Value: cur.Color, Options: fixed(colors)},
		{Key: "start", Label: "Start", Value: dateValue(cur.StartDate), Placeholder: dateHint},
		{Key: "due", Label: "Due", Value: dateValue(cur.DueDate), Placeholder: dateHint},
	}, func(ctx context.Context, v values) (messages.Done, error) {
		start, due, err := m.dates(v)
		if err != nil {
			return messages.Done{}, err
		}
		priority, err := domain.ParsePriority(v["priority"])
		if err != nil {
			return messages.Done{}, err
		}
		apply := func(x *project.Project) {
			x.Name, x.Description, x.Color, x.Priority, x.StartDate, x.DueDate = v["name"], v["description"], v["color"], priority, start, due
			x.SetStatus(project.Status(v["status"]), m.now())
		}
		if p != nil {
			saved, err := m.opts.Projects.Edit(ctx, p.ID, apply)
			return messages.Done{Notice: "Saved " + saved.Name}, err
		}
		created, err := m.opts.Projects.CreateWith(ctx, apply)
		return messages.Done{Notice: "Created " + created.Name, GoTo: &screens.Route{Kind: screens.Project, ID: created.ID}}, err
	})
}

// taskForm edits t, or creates a task when t is nil. A new task starts with
// what the current screen suggests.
func (m *Model) taskForm(t *task.Task, parentID string) {
	title, cur := "Edit task", task.Task{Status: task.Todo}
	today := m.today()
	switch {
	case t != nil:
		cur = *t
	case parentID != "":
		parent, _ := m.data.Task(parentID)
		title = "New subtask of " + parent.Title
	default:
		title = "New task"
		at := m.target()
		switch m.route.Kind {
		case screens.Project:
			cur.ProjectID = m.route.ID
			if at.Kind == screens.Section {
				cur.SectionID = at.ID
			} else if x, ok := m.data.Task(at.ID); ok {
				cur.SectionID = x.SectionID
			} else if at.Kind == screens.Milestone {
				cur.MilestoneID = at.ID
			}
		case screens.Today:
			cur.DueDate = &today
		case screens.Calendar:
			day := m.day
			cur.DueDate = &day
		case screens.Day:
			if d, err := domain.ParseDate(m.route.ID); err == nil {
				cur.DueDate = &d
			}
		case screens.Tag:
			for _, g := range m.data.Tags {
				if g.ID == m.route.ID {
					cur.Tags = []string{g.Name}
				}
			}
		}
		if at.Kind == screens.Project {
			cur.ProjectID = at.ID
		}
	}
	var statuses []components.Option
	for _, s := range task.Statuses {
		statuses = append(statuses, components.Option{Value: string(s), Label: s.Label()})
	}
	fields := []components.Field{
		{Key: "title", Label: "Title", Value: cur.Title},
		{Key: "description", Label: "Description", Value: cur.Description, Lines: 4},
		{Key: "status", Label: "Status", Value: string(cur.Status), Options: fixed(statuses)},
		{Key: "priority", Label: "Priority", Value: cur.Priority.String(), Options: fixed(priorityOptions())},
		{Key: "start", Label: "Start", Value: dateValue(cur.StartDate), Placeholder: dateHint},
		{Key: "due", Label: "Due", Value: dateValue(cur.DueDate), Placeholder: dateHint},
		{Key: "tags", Label: "Tags", Value: strings.Join(cur.Tags, " "), Placeholder: "separated by spaces"},
	}
	if parentID == "" { // a subtask lives where its parent does
		data := m.data
		fields = append(fields,
			components.Field{Key: "project", Label: "Project", Value: cur.ProjectID, Options: fixed(m.projectOptions(cur.ProjectID))},
			components.Field{Key: "section", Label: "Section", Value: cur.SectionID, Options: func(value func(string) string) []components.Option {
				out := []components.Option{{Label: "None"}}
				for _, s := range data.ProjectSections(value("project")) {
					out = append(out, components.Option{Value: s.ID, Label: s.Name})
				}
				return out
			}},
			components.Field{Key: "milestone", Label: "Milestone", Value: cur.MilestoneID, Options: func(value func(string) string) []components.Option {
				out := []components.Option{{Label: "None"}}
				for _, s := range data.ProjectMilestones(value("project")) {
					out = append(out, components.Option{Value: s.ID, Label: s.Name})
				}
				return out
			}})
	}
	m.openForm(title, fields, func(ctx context.Context, v values) (messages.Done, error) {
		start, due, err := m.dates(v)
		if err != nil {
			return messages.Done{}, err
		}
		priority, err := domain.ParsePriority(v["priority"])
		if err != nil {
			return messages.Done{}, err
		}
		tags, err := tag.ParseList(v["tags"])
		if err != nil {
			return messages.Done{}, err
		}
		if t != nil {
			saved, err := m.opts.Tasks.Edit(ctx, t.ID, func(x *task.Task) {
				x.Title, x.Description, x.Priority, x.StartDate, x.DueDate, x.Tags = v["title"], v["description"], priority, start, due, tags
				x.ProjectID, x.SectionID, x.MilestoneID = v["project"], v["section"], v["milestone"]
				x.SetStatus(task.Status(v["status"]), m.now())
			})
			return messages.Done{Notice: "Saved " + saved.Title}, err
		}
		created, err := m.opts.Tasks.Create(ctx, task.Draft{
			Title: v["title"], Description: v["description"], ProjectID: v["project"], SectionID: v["section"],
			MilestoneID: v["milestone"], ParentID: parentID, Status: task.Status(v["status"]), Priority: priority,
			StartDate: start, DueDate: due, Tags: tags,
		})
		done := messages.Done{Notice: "Created " + created.Title}
		if parentID == "" { // stay on the parent, ready to add another subtask
			done.Select = &screens.Route{Kind: screens.Task, ID: created.ID}
		}
		return done, err
	})
}

func (m *Model) noteForm(n *note.Note) {
	title, cur := "Note properties", note.Note{}
	if n != nil {
		cur = *n
	} else {
		title = "New note"
		if at := m.target(); at.Kind == screens.Project {
			cur.ProjectID = at.ID
		} else if m.route.Kind == screens.Project {
			cur.ProjectID = m.route.ID
		} else if m.doc != nil {
			cur.ProjectID = m.doc.note.ProjectID
		}
	}
	m.openForm(title, []components.Field{
		{Key: "title", Label: "Title", Value: cur.Title},
		{Key: "project", Label: "Project", Value: cur.ProjectID, Options: fixed(m.projectOptions(cur.ProjectID))},
		{Key: "tags", Label: "Tags", Value: strings.Join(cur.Tags, " "), Placeholder: "separated by spaces"},
	}, func(ctx context.Context, v values) (messages.Done, error) {
		tags, err := tag.ParseList(v["tags"])
		if err != nil {
			return messages.Done{}, err
		}
		if n != nil {
			saved, err := m.opts.Notes.Edit(ctx, n.ID, func(x *note.Note) { x.Title, x.ProjectID, x.Tags = v["title"], v["project"], tags })
			return messages.Done{Notice: "Saved " + saved.Title}, err
		}
		created, err := m.opts.Notes.Create(ctx, v["title"], v["project"], "", tags)
		return messages.Done{Notice: "Created " + created.Title, GoTo: &screens.Route{Kind: screens.Note, ID: created.ID}}, err
	})
}

// currentProject is the project that sections and milestones are added to.
func (m *Model) currentProject() (string, bool) {
	if at := m.target(); at.Kind == screens.Project {
		return at.ID, true
	}
	if m.route.Kind == screens.Project {
		return m.route.ID, true
	}
	m.fail("Open a project first")
	return "", false
}

func (m *Model) sectionForm(s *project.Section) {
	if s != nil {
		m.openForm("Rename section", []components.Field{{Key: "name", Label: "Name", Value: s.Name}},
			func(ctx context.Context, v values) (messages.Done, error) {
				return messages.Done{Notice: "Section renamed"}, m.opts.Projects.RenameSection(ctx, s.ID, v["name"])
			})
		return
	}
	id, ok := m.currentProject()
	if !ok {
		return
	}
	m.openForm("New section", []components.Field{{Key: "name", Label: "Name"}},
		func(ctx context.Context, v values) (messages.Done, error) {
			s, err := m.opts.Projects.AddSection(ctx, id, v["name"])
			return messages.Done{Notice: "Created " + s.Name, Select: &screens.Route{Kind: screens.Section, ID: s.ID}}, err
		})
}

func (m *Model) milestoneForm(x *milestone.Milestone) {
	title, cur, id := "Edit milestone", milestone.Milestone{}, ""
	if x != nil {
		cur = *x
	} else {
		var ok bool
		if id, ok = m.currentProject(); !ok {
			return
		}
		title = "New milestone"
	}
	m.openForm(title, []components.Field{
		{Key: "name", Label: "Name", Value: cur.Name},
		{Key: "description", Label: "Description", Value: cur.Description, Lines: 4},
		{Key: "due", Label: "Due", Value: dateValue(cur.DueDate), Placeholder: dateHint},
	}, func(ctx context.Context, v values) (messages.Done, error) {
		_, due, err := m.dates(v)
		if err != nil {
			return messages.Done{}, err
		}
		if x != nil {
			return messages.Done{Notice: "Milestone saved"}, m.opts.Milestones.Edit(ctx, x.ID, func(e *milestone.Milestone) {
				e.Name, e.Description, e.DueDate = v["name"], v["description"], due
			})
		}
		created, err := m.opts.Milestones.Create(ctx, id, v["name"], v["description"], due)
		return messages.Done{Notice: "Created " + created.Name, Select: &screens.Route{Kind: screens.Milestone, ID: created.ID}}, err
	})
}

func (m *Model) filterForm() {
	hint := "words #tag"
	switch m.route.Kind {
	case screens.Tasks:
		hint = "words #tag !high @project is:done"
	case screens.Project:
		hint = "words #tag !high is:done"
	case screens.Notes:
	default:
		m.fail("This screen has no filter; press / to search everything")
		return
	}
	m.form = components.NewForm("Filter", components.Field{Key: "filter", Label: "Show", Value: m.filters[m.route], Placeholder: hint})
	m.submit = func(f *components.Form) tea.Cmd {
		text := strings.TrimSpace(f.Value("filter"))
		if m.route.Kind != screens.Notes {
			if _, err := task.ParseFilter(text); err != nil {
				f.Err = m.explain(err)
				return nil
			}
		}
		m.filters[m.route] = text
		m.form = nil
		return nil
	}
}
