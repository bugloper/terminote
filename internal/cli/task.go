package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
	"github.com/bugloper/terminote/internal/domain/task"
)

func (c *call) findTasks(refs ...string) ([]task.Task, error) {
	all, err := c.Tasks.List(c.ctx)
	if err != nil {
		return nil, err
	}
	var out []task.Task
	for _, ref := range refs {
		t, err := match("task", ref, all, func(t task.Task) string { return t.ID })
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func taskFlags(f *pflag.FlagSet) {
	f.StringP("description", "d", "", "description")
	f.StringP("project", "P", "", "project slug or name; empty for none")
	f.String("status", "", "todo, in progress, done or cancelled")
	f.StringP("priority", "p", "", "none, low, medium, high or urgent")
	f.String("start", "", "start date, such as 2026-05-01, today or +3")
	f.String("due", "", "due date, such as fri or tomorrow")
	f.StringSliceP("tag", "t", nil, "tag; repeat for several, empty for none")
}

// taskChange returns a change that sets every flag given on the command line.
func (c *call) taskChange() (func(*task.Task), error) {
	f, today := c.cmd.Flags(), c.Today()
	var changes []func(*task.Task)
	var failure error
	f.Visit(func(flag *pflag.Flag) {
		v := flag.Value.String()
		var err error
		switch flag.Name {
		case "title":
			changes = append(changes, func(t *task.Task) { t.Title = v })
		case "description":
			changes = append(changes, func(t *task.Task) { t.Description = v })
		case "project":
			id := ""
			if v != "" {
				p, findErr := c.findProject(v)
				id, err = p.ID, findErr
			}
			changes = append(changes, func(t *task.Task) {
				if t.ProjectID != id { // sections and milestones belong to a project
					t.ProjectID, t.SectionID, t.MilestoneID = id, "", ""
				}
			})
		case "status":
			var s task.Status
			s, err = task.ParseStatus(v)
			changes = append(changes, func(t *task.Task) { t.SetStatus(s, c.now()) })
		case "priority":
			var p domain.Priority
			p, err = domain.ParsePriority(v)
			changes = append(changes, func(t *task.Task) { t.Priority = p })
		case "start":
			var d *domain.Date
			d, err = domain.ParseDateInput("start date", v, today)
			changes = append(changes, func(t *task.Task) { t.StartDate = d })
		case "due":
			var d *domain.Date
			d, err = domain.ParseDateInput("due date", v, today)
			changes = append(changes, func(t *task.Task) { t.DueDate = d })
		case "tag":
			var tags []string
			tags, err = c.tagFlag()
			changes = append(changes, func(t *task.Task) { t.Tags = tags })
		}
		if failure == nil {
			failure = err
		}
	})
	return func(t *task.Task) {
		for _, change := range changes {
			change(t)
		}
	}, failure
}

func (c *call) tagFlag() ([]string, error) {
	raw, err := c.cmd.Flags().GetStringSlice("tag")
	if err != nil {
		return nil, err
	}
	return tag.ParseList(strings.Join(raw, " "))
}

func (c *call) showTask(t task.Task, verb string) error {
	slugs, err := c.slugs()
	if err != nil {
		return err
	}
	return c.say(taskToJSON(t, slugs[t.ProjectID]), "%s %s  %s", verb, shortID(t.ID), t.Title)
}

func taskCommand(o *options) *cobra.Command {
	var parent string
	add := o.command("add TITLE", "Add a task", cobra.ExactArgs(1), func(c *call) error {
		change, err := c.taskChange()
		if err != nil {
			return err
		}
		var x task.Task
		change(&x)
		d := task.Draft{
			Title: c.args[0], Description: x.Description, ProjectID: x.ProjectID, Status: x.Status,
			Priority: x.Priority, StartDate: x.StartDate, DueDate: x.DueDate, Tags: x.Tags,
		}
		if parent != "" {
			ps, err := c.findTasks(parent)
			if err != nil {
				return err
			}
			if d.ProjectID != "" && d.ProjectID != ps[0].ProjectID {
				return errors.New("a subtask belongs to the project of its parent; leave out --project")
			}
			d.ParentID = ps[0].ID
		}
		t, err := c.Tasks.Create(c.ctx, d)
		if err != nil {
			return err
		}
		return c.showTask(t, "Added")
	})
	taskFlags(add.Flags())
	add.Flags().StringVar(&parent, "parent", "", "id of the task this is a subtask of")

	edit := o.command("edit TASK", "Change a task", cobra.ExactArgs(1), func(c *call) error {
		ts, err := c.findTasks(c.args[0])
		if err != nil {
			return err
		}
		change, err := c.taskChange()
		if err != nil {
			return err
		}
		t, err := c.Tasks.Edit(c.ctx, ts[0].ID, change)
		if err != nil {
			return err
		}
		return c.showTask(t, "Saved")
	})
	edit.Flags().String("title", "", "new title")
	taskFlags(edit.Flags())

	show := o.command("show TASK", "Show one task", cobra.ExactArgs(1), func(c *call) error {
		ts, err := c.findTasks(c.args[0])
		if err != nil {
			return err
		}
		t := ts[0]
		slugs, err := c.slugs()
		if err != nil {
			return err
		}
		return c.show(taskToJSON(t, slugs[t.ProjectID]), func(w io.Writer) {
			line := func(name, value string) {
				if value != "" {
					_, _ = fmt.Fprintf(w, "%-10s%s\n", name, value)
				}
			}
			_, _ = fmt.Fprintln(w, t.Title)
			line("Id", t.ID)
			line("Status", t.Status.Label())
			line("Priority", t.Priority.String())
			line("Project", slugs[t.ProjectID])
			line("Start", dash(t.StartDate))
			line("Due", dash(t.DueDate))
			line("Tags", strings.Join(t.Tags, ", "))
			if t.Description != "" {
				_, _ = fmt.Fprintf(w, "\n%s\n", t.Description)
			}
		})
	})

	setStatus := func(use, short, verb string, s task.Status) *cobra.Command {
		return o.command(use+" TASK...", short, cobra.MinimumNArgs(1), func(c *call) error {
			ts, err := c.findTasks(c.args...)
			if err != nil {
				return err
			}
			var ids []string
			for _, t := range ts {
				ids = append(ids, t.ID)
			}
			if err := c.Tasks.SetStatus(c.ctx, s, ids...); err != nil {
				return err
			}
			slugs, err := c.slugs()
			if err != nil {
				return err
			}
			out := []taskJSON{}
			for i, id := range ids { // read back what was stored
				if ts[i], err = c.Tasks.Get(c.ctx, id); err != nil {
					return err
				}
				out = append(out, taskToJSON(ts[i], slugs[ts[i].ProjectID]))
			}
			return c.show(out, func(w io.Writer) {
				for _, t := range ts {
					_, _ = fmt.Fprintf(w, "%s %s  %s\n", verb, shortID(t.ID), t.Title)
				}
			})
		})
	}

	var yes bool
	del := o.command("delete TASK", "Delete a task and its subtasks", cobra.ExactArgs(1), func(c *call) error {
		ts, err := c.findTasks(c.args[0])
		if err != nil {
			return err
		}
		if err := c.confirm(yes, fmt.Sprintf("Delete %q and its subtasks?", ts[0].Title)); err != nil {
			return err
		}
		if err := c.Tasks.Delete(c.ctx, ts[0].ID); err != nil {
			return err
		}
		return c.showTask(ts[0], "Deleted")
	})
	del.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")

	return group("task", "Manage tasks", add, taskList(o), show, edit,
		setStatus("done", "Complete tasks", "Completed", task.Done),
		setStatus("reopen", "Reopen completed tasks", "Reopened", task.Todo), del)
}

func taskList(o *options) *cobra.Command {
	flags := map[string]*bool{}
	var projectRef, filter string
	cmd := o.command("list", "List tasks (open ones unless told otherwise)", cobra.NoArgs, func(c *call) error {
		view := task.ViewAll
		for _, v := range []task.View{task.ViewToday, task.ViewUpcoming, task.ViewOverdue, task.ViewCompleted} {
			if *flags[string(v)] {
				view = v
			}
		}
		f, err := task.ParseFilter(filter)
		if err != nil {
			return err
		}
		data, err := c.Library.Load(c.ctx)
		if err != nil {
			return err
		}
		if projectRef != "" {
			p, err := c.findProject(projectRef)
			if err != nil {
				return err
			}
			f.Project = p.Slug
		}
		out, rows := []taskJSON{}, [][]string{}
		for _, n := range task.Tree(data.FilterTasks(view, f, c.Today()), data.Tasks) {
			t := n.Task
			p, _ := data.Project(t.ProjectID)
			slug := p.Slug
			if slug == "" {
				slug = "-"
			}
			out = append(out, taskToJSON(t, p.Slug))
			rows = append(rows, []string{shortID(t.ID), t.Status.Label(), t.Priority.String(), dash(t.DueDate), slug, strings.Repeat("  ", n.Depth) + t.Title})
		}
		return c.show(out, func(w io.Writer) { table(w, "No tasks found.", "ID\tSTATUS\tPRIORITY\tDUE\tPROJECT\tTITLE", rows) })
	})
	for name, help := range map[string]string{
		"today": "due or starting today, and overdue", "upcoming": "due later", "overdue": "past their due date", "completed": "finished",
	} {
		flags[name] = cmd.Flags().Bool(name, false, "tasks "+help)
	}
	cmd.MarkFlagsMutuallyExclusive("today", "upcoming", "overdue", "completed")
	cmd.Flags().StringVarP(&projectRef, "project", "P", "", "only this project")
	cmd.Flags().StringVarP(&filter, "filter", "f", "", `words plus #tag, !priority, @project or is:status`)
	return cmd
}
