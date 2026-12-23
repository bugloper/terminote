package cli

import (
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
)

func (c *call) findProject(ref string) (project.Project, error) {
	ps, err := c.Projects.List(c.ctx)
	if err != nil {
		return project.Project{}, err
	}
	// Slugs are unique and names are not, so a slug wins.
	for _, p := range ps {
		if p.Slug == ref {
			return p, nil
		}
	}
	return match("project", ref, ps, func(p project.Project) string { return p.ID }, func(p project.Project) string { return p.Name })
}

// slugs maps project ids to slugs.
func (c *call) slugs() (map[string]string, error) {
	ps, err := c.Projects.List(c.ctx)
	out := map[string]string{}
	for _, p := range ps {
		out[p.ID] = p.Slug
	}
	return out, err
}

// projectFlags are the fields that create and edit share.
func projectFlags(f *pflag.FlagSet) {
	f.StringP("description", "d", "", "description")
	f.String("status", "", "planning, active, on hold or completed")
	f.StringP("priority", "p", "", "none, low, medium, high or urgent")
	f.String("color", "", "blue, green, amber, red, violet, teal or gray")
	f.String("start", "", "start date, such as 2026-05-01, today or +3")
	f.String("due", "", "due date")
}

// projectChange returns a change that sets every flag given on the command line.
// All values are parsed here, before anything is written.
func (c *call) projectChange() (func(*project.Project), error) {
	f, today := c.cmd.Flags(), c.Today()
	var changes []func(*project.Project)
	var failure error
	f.Visit(func(flag *pflag.Flag) {
		v := flag.Value.String()
		var err error
		switch flag.Name {
		case "name":
			changes = append(changes, func(p *project.Project) { p.Name = v })
		case "description":
			changes = append(changes, func(p *project.Project) { p.Description = v })
		case "color":
			changes = append(changes, func(p *project.Project) { p.Color = v })
		case "status":
			var s project.Status
			s, err = project.ParseStatus(v)
			changes = append(changes, func(p *project.Project) { p.SetStatus(s, c.now()) })
		case "priority":
			var pr domain.Priority
			pr, err = domain.ParsePriority(v)
			changes = append(changes, func(p *project.Project) { p.Priority = pr })
		case "start":
			var d *domain.Date
			d, err = domain.ParseDateInput("start date", v, today)
			changes = append(changes, func(p *project.Project) { p.StartDate = d })
		case "due":
			var d *domain.Date
			d, err = domain.ParseDateInput("due date", v, today)
			changes = append(changes, func(p *project.Project) { p.DueDate = d })
		}
		if failure == nil {
			failure = err
		}
	})
	return func(p *project.Project) {
		for _, change := range changes {
			change(p)
		}
	}, failure
}

func projectCommand(o *options) *cobra.Command {
	create := o.command("create NAME", "Create a project", cobra.ExactArgs(1), func(c *call) error {
		change, err := c.projectChange()
		if err != nil {
			return err
		}
		p, err := c.Projects.CreateWith(c.ctx, func(p *project.Project) { p.Name = c.args[0]; change(p) })
		if err != nil {
			return err
		}
		return c.say(projectToJSON(p), "Created %s (%s)", p.Name, p.Slug)
	})
	projectFlags(create.Flags())

	edit := o.command("edit PROJECT", "Change a project", cobra.ExactArgs(1), func(c *call) error {
		p, err := c.findProject(c.args[0])
		if err != nil {
			return err
		}
		change, err := c.projectChange()
		if err != nil {
			return err
		}
		if p, err = c.Projects.Edit(c.ctx, p.ID, change); err != nil {
			return err
		}
		return c.say(projectToJSON(p), "Saved %s (%s)", p.Name, p.Slug)
	})
	edit.Flags().String("name", "", "new name")
	projectFlags(edit.Flags())

	var all bool
	list := o.command("list", "List projects", cobra.NoArgs, func(c *call) error {
		ps, err := c.Projects.List(c.ctx)
		if err != nil {
			return err
		}
		out, rows := []projectJSON{}, [][]string{}
		for _, p := range ps {
			if p.Status == project.Archived && !all {
				continue
			}
			out = append(out, projectToJSON(p))
			rows = append(rows, []string{p.Slug, p.Name, p.Status.Label(), p.Priority.String(), dash(p.DueDate)})
		}
		return c.show(out, func(w io.Writer) {
			table(w, `No projects yet. Create one with: terminote project create "Name"`, "SLUG\tNAME\tSTATUS\tPRIORITY\tDUE", rows)
		})
	})
	list.Flags().BoolVarP(&all, "all", "a", false, "include archived projects")

	archive := func(use, short, verb string, archived bool) *cobra.Command {
		return o.command(use, short, cobra.ExactArgs(1), func(c *call) error {
			p, err := c.findProject(c.args[0])
			if err != nil {
				return err
			}
			if p, err = c.Projects.SetArchived(c.ctx, p.ID, archived); err != nil {
				return err
			}
			return c.say(projectToJSON(p), "%s %s", verb, p.Name)
		})
	}
	return group("project", "Manage projects", create, list, edit,
		archive("archive PROJECT", "Hide a project without deleting it", "Archived", true),
		archive("restore PROJECT", "Bring back an archived project", "Restored", false))
}

func dash(d *domain.Date) string {
	if d == nil {
		return "-"
	}
	return d.String()
}
