package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/bugloper/terminote/internal/application/backup"
	"github.com/bugloper/terminote/internal/infrastructure/database"
	"github.com/bugloper/terminote/internal/infrastructure/filesystem"
)

func backupCommand(o *options) *cobra.Command {
	create := o.command("create [FILE]", "Back up everything to a new file", cobra.MaximumNArgs(1), func(c *call) error {
		path, err := c.Backup.Create(c.ctx, firstArg(c.args))
		if err != nil {
			return err
		}
		return c.say(map[string]string{"path": path}, "Backup saved to %s", path)
	})
	list := o.command("list", "List backups, latest first", cobra.NoArgs, func(c *call) error {
		files, err := c.Backup.List()
		if err != nil {
			return err
		}
		rows := [][]string{}
		for _, f := range files {
			rows = append(rows, []string{f.Time.In(c.Config.Location()).Format("2006-01-02 15:04"), fmt.Sprint(f.Size), f.Path})
		}
		return c.show(append([]backup.File{}, files...), func(w io.Writer) {
			table(w, "No backups yet. Make one with: terminote backup create", "TIME\tBYTES\tFILE", rows)
		})
	})
	var yes bool
	restore := o.command("restore FILE", "Replace all current data with a backup", cobra.ExactArgs(1), func(c *call) error {
		if err := c.confirm(yes, "Replace all current data with "+c.args[0]+"? The current data is backed up first."); err != nil {
			return err
		}
		safety, err := c.Backup.Restore(c.ctx, c.args[0])
		if err != nil {
			return err
		}
		return c.say(map[string]string{"previous_data": safety}, "Restored %s\nThe previous data is in %s", c.args[0], safety)
	})
	restore.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	return group("backup", "Back up and restore", create, list, restore)
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func exportCommand(o *options) *cobra.Command {
	md := o.command("markdown DIR", "Write every note as a .md file into a new or empty directory", cobra.ExactArgs(1), func(c *call) error {
		notes, err := c.Notes.ListFull(c.ctx)
		if err != nil {
			return err
		}
		slugs, err := c.slugs()
		if err != nil {
			return err
		}
		attachments, err := c.Notes.Attachments(c.ctx)
		if err != nil {
			return err
		}
		n, err := filesystem.WriteMarkdown(c.args[0], filesystem.Export{
			Notes: notes, ProjectSlug: slugs, Attachments: attachments,
			Data: func(id string) ([]byte, error) { _, data, err := c.Notes.AttachmentData(c.ctx, id); return data, err },
		})
		if err != nil {
			return err
		}
		return c.say(map[string]any{"path": c.args[0], "files": n}, "Wrote %d files to %s", n, c.args[0])
	})
	workspace := o.command("json [FILE]", "Write the whole workspace to a new JSON file", cobra.MaximumNArgs(1), func(c *call) error {
		path, err := c.Backup.Export(c.ctx, firstArg(c.args))
		if err != nil {
			return err
		}
		return c.say(map[string]string{"path": path}, "Exported to %s", path)
	})
	return group("export", "Export notes or the whole workspace", md, workspace)
}

func importCommand(o *options) *cobra.Command {
	md := o.command("markdown PATH...", "Import .md files, or directories of them", cobra.MinimumNArgs(1), func(c *call) error {
		docs, err := filesystem.ReadMarkdown(c.args)
		if err != nil {
			return err
		}
		added, skipped, err := c.Notes.Import(c.ctx, docs)
		if err != nil {
			return err
		}
		return c.say(map[string]int{"added": added, "skipped": skipped}, "Imported %d notes, skipped %d that already exist", added, skipped)
	})
	workspace := o.command("json FILE", "Add an exported workspace to this one", cobra.ExactArgs(1), func(c *call) error {
		r, err := c.Backup.Import(c.ctx, c.args[0])
		if err != nil {
			return err
		}
		return c.say(map[string]int{"projects": r.Projects, "tasks": r.Tasks, "notes": r.Notes, "skipped": r.Skipped},
			"Imported %d projects, %d tasks and %d notes; skipped %d items that already exist", r.Projects, r.Tasks, r.Notes, r.Skipped)
	})
	return group("import", "Import notes or a whole workspace", md, workspace)
}

func doctorCommand(o *options) *cobra.Command {
	return o.command("doctor", "Check that the data is healthy", cobra.NoArgs, func(c *call) error {
		out := []database.Check{{Name: "config", OK: true, Detail: c.Config.Path()}, {Name: "file", OK: true, Detail: c.Config.Database.Path}}
		healthy := true
		for _, r := range c.Diagnose(c.ctx) {
			out = append(out, r)
			healthy = healthy && r.OK
		}
		err := c.show(out, func(w io.Writer) {
			for _, r := range out {
				mark := "ok  "
				if !r.OK {
					mark = "FAIL"
				}
				_, _ = fmt.Fprintf(w, "%s  %-12s %s\n", mark, r.Name, r.Detail)
			}
		})
		if err == nil && !healthy {
			err = errors.New("some checks failed; 'terminote backup restore' brings back an earlier copy")
		}
		return err
	})
}
