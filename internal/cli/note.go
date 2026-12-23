package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/tag"
)

func (c *call) now() time.Time { return time.Now().In(c.Config.Location()) }

// findNote returns a note with its content.
func (c *call) findNote(ref string) (note.Note, error) {
	all, err := c.Notes.List(c.ctx)
	if err != nil {
		return note.Note{}, err
	}
	n, err := match("note", ref, all, func(n note.Note) string { return n.ID }, func(n note.Note) string { return n.Title })
	if err != nil {
		return note.Note{}, err
	}
	return c.Notes.Get(c.ctx, n.ID)
}

func (c *call) showNote(n note.Note, verb string) error {
	slugs, err := c.slugs()
	if err != nil {
		return err
	}
	return c.say(noteToJSON(n, slugs[n.ProjectID]), "%s %s  %s", verb, shortID(n.ID), n.Title)
}

func (c *call) printNote(n note.Note) error {
	slugs, err := c.slugs()
	if err != nil {
		return err
	}
	return c.show(noteWithContent(n, slugs[n.ProjectID]), func(w io.Writer) {
		_, _ = io.WriteString(w, n.Content)
		if n.Content != "" && !strings.HasSuffix(n.Content, "\n") {
			_, _ = io.WriteString(w, "\n")
		}
	})
}

func noteCommand(o *options) *cobra.Command {
	var projectRef, content, file string
	create := o.command("new TITLE", "Create a note", cobra.ExactArgs(1), func(c *call) error {
		tags, err := c.tagFlag()
		if err != nil {
			return err
		}
		projectID := ""
		if projectRef != "" {
			p, err := c.findProject(projectRef)
			if err != nil {
				return err
			}
			projectID = p.ID
		}
		text := content
		if file != "" {
			var body []byte
			if file == "-" {
				body, err = io.ReadAll(c.cmd.InOrStdin())
			} else {
				body, err = os.ReadFile(file)
			}
			if err != nil {
				return err
			}
			text = string(body)
		}
		n, err := c.Notes.Create(c.ctx, c.args[0], projectID, text, tags)
		if err != nil {
			return err
		}
		return c.showNote(n, "Created")
	})
	create.Flags().StringVarP(&projectRef, "project", "P", "", "project slug or name")
	create.Flags().StringSliceP("tag", "t", nil, "tag; repeat for several")
	create.Flags().StringVarP(&content, "content", "c", "", "Markdown text")
	create.Flags().StringVarP(&file, "file", "f", "", "read the text from this file, or - for standard input")
	create.MarkFlagsMutuallyExclusive("content", "file")

	var all bool
	list := o.command("list", "List notes, latest change first", cobra.NoArgs, func(c *call) error {
		ns, err := c.Notes.List(c.ctx)
		if err != nil {
			return err
		}
		slugs, err := c.slugs()
		if err != nil {
			return err
		}
		out, rows := []noteJSON{}, [][]string{}
		for _, n := range ns {
			if n.ArchivedAt != nil && !all {
				continue
			}
			out = append(out, noteToJSON(n, slugs[n.ProjectID]))
			slug := slugs[n.ProjectID]
			if slug == "" {
				slug = "-"
			}
			rows = append(rows, []string{shortID(n.ID), n.UpdatedAt.In(c.Config.Location()).Format("2006-01-02 15:04"), slug, n.Title})
		}
		return c.show(out, func(w io.Writer) {
			table(w, `No notes yet. Create one with: terminote note new "Title"`, "ID\tUPDATED\tPROJECT\tTITLE", rows)
		})
	})
	list.Flags().BoolVarP(&all, "all", "a", false, "include archived notes")

	show := o.command("show NOTE", "Print a note's Markdown", cobra.ExactArgs(1), func(c *call) error {
		n, err := c.findNote(c.args[0])
		if err != nil {
			return err
		}
		return c.printNote(n)
	})

	archive := func(use, short, verb string, archived bool) *cobra.Command {
		return o.command(use, short, cobra.ExactArgs(1), func(c *call) error {
			n, err := c.findNote(c.args[0])
			if err != nil {
				return err
			}
			if n, err = c.Notes.SetArchived(c.ctx, n.ID, archived); err != nil {
				return err
			}
			return c.showNote(n, verb)
		})
	}

	var yes bool
	del := o.command("delete NOTE", "Delete a note and its attachments", cobra.ExactArgs(1), func(c *call) error {
		n, err := c.findNote(c.args[0])
		if err != nil {
			return err
		}
		if err := c.confirm(yes, fmt.Sprintf("Delete %q and its attachments?", n.Title)); err != nil {
			return err
		}
		if err := c.Notes.Delete(c.ctx, n.ID); err != nil {
			return err
		}
		return c.showNote(n, "Deleted")
	})
	del.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")

	return group("note", "Manage notes", create, list, show,
		archive("archive NOTE", "Hide a note without deleting it", "Archived", true),
		archive("restore NOTE", "Bring back an archived note", "Restored", false), del, attachmentCommand(o))
}

type attachmentJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

func (c *call) noteAttachments(ref string) (note.Note, []note.Attachment, error) {
	n, err := c.findNote(ref)
	if err != nil {
		return n, nil, err
	}
	all, err := c.Notes.Attachments(c.ctx)
	var out []note.Attachment
	for _, a := range all {
		if a.NoteID == n.ID {
			out = append(out, a)
		}
	}
	return n, out, err
}

func (c *call) findAttachment(noteRef, ref string) (note.Attachment, error) {
	_, as, err := c.noteAttachments(noteRef)
	if err != nil {
		return note.Attachment{}, err
	}
	return match("attachment", ref, as, func(a note.Attachment) string { return a.ID }, func(a note.Attachment) string { return a.Name })
}

func attachmentCommand(o *options) *cobra.Command {
	toJSON := func(a note.Attachment) attachmentJSON { return attachmentJSON{a.ID, a.Name, a.Size, a.CreatedAt} }
	add := o.command("add NOTE FILE", "Store a copy of a file with a note", cobra.ExactArgs(2), func(c *call) error {
		n, err := c.findNote(c.args[0])
		if err != nil {
			return err
		}
		info, err := os.Stat(c.args[1])
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", c.args[1])
		}
		if info.Size() > note.MaxAttachment {
			return fmt.Errorf("%s is too large; the limit is %d MB", c.args[1], note.MaxAttachment>>20)
		}
		data, err := os.ReadFile(c.args[1])
		if err != nil {
			return err
		}
		a, err := c.Notes.Attach(c.ctx, n.ID, filepath.Base(c.args[1]), data)
		if err != nil {
			return err
		}
		return c.say(toJSON(a), "Attached %s to %s", a.Name, n.Title)
	})
	list := o.command("list NOTE", "List a note's attachments", cobra.ExactArgs(1), func(c *call) error {
		_, as, err := c.noteAttachments(c.args[0])
		if err != nil {
			return err
		}
		out, rows := []attachmentJSON{}, [][]string{}
		for _, a := range as {
			out = append(out, toJSON(a))
			rows = append(rows, []string{shortID(a.ID), fmt.Sprint(a.Size), a.Name})
		}
		return c.show(out, func(w io.Writer) { table(w, "No attachments.", "ID\tBYTES\tNAME", rows) })
	})
	save := o.command("save NOTE ATTACHMENT FILE", "Write an attachment to a new file", cobra.ExactArgs(3), func(c *call) error {
		a, err := c.findAttachment(c.args[0], c.args[1])
		if err != nil {
			return err
		}
		_, data, err := c.Notes.AttachmentData(c.ctx, a.ID)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(c.args[2], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // never overwrites
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		return c.say(toJSON(a), "Saved %s", c.args[2])
	})
	var yes bool
	del := o.command("delete NOTE ATTACHMENT", "Delete an attachment", cobra.ExactArgs(2), func(c *call) error {
		a, err := c.findAttachment(c.args[0], c.args[1])
		if err != nil {
			return err
		}
		if err := c.confirm(yes, fmt.Sprintf("Delete the attachment %q?", a.Name)); err != nil {
			return err
		}
		if err := c.Notes.DeleteAttachment(c.ctx, a.ID); err != nil {
			return err
		}
		return c.say(toJSON(a), "Deleted %s", a.Name)
	})
	del.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	return group("attachment", "Manage files stored with notes", add, list, save, del)
}

func dailyCommand(o *options) *cobra.Command {
	return o.command("daily [DATE]", "Print the daily note, creating it if needed", cobra.MaximumNArgs(1), func(c *call) error {
		day := c.Today()
		if len(c.args) == 1 {
			d, err := domain.ParseDateInput("date", c.args[0], day)
			if err != nil {
				return err
			}
			if d != nil {
				day = *d
			}
		}
		n, err := c.Notes.Daily(c.ctx, day)
		if err != nil {
			return err
		}
		return c.printNote(n)
	})
}

type tagJSON struct {
	Name  string `json:"name"`
	Notes int    `json:"notes"`
	Tasks int    `json:"tasks"`
}

func (c *call) findTag(name string) (tag.Tag, error) {
	ts, err := c.Tags.List(c.ctx)
	if err != nil {
		return tag.Tag{}, err
	}
	return match("tag", strings.TrimPrefix(name, "#"), ts, func(t tag.Tag) string { return t.ID }, func(t tag.Tag) string { return t.Name })
}

func tagCommand(o *options) *cobra.Command {
	list := o.command("list", "List tags and how often they are used", cobra.NoArgs, func(c *call) error {
		data, err := c.Library.Load(c.ctx)
		if err != nil {
			return err
		}
		out, rows := []tagJSON{}, [][]string{}
		for _, t := range data.Tags {
			notes, tasks := data.TagUse(t.Name)
			out = append(out, tagJSON{t.Name, notes, tasks})
			rows = append(rows, []string{t.Name, fmt.Sprint(notes), fmt.Sprint(tasks)})
		}
		return c.show(out, func(w io.Writer) { table(w, "No tags yet.", "TAG\tNOTES\tTASKS", rows) })
	})
	rename := o.command("rename TAG NAME", "Rename a tag everywhere", cobra.ExactArgs(2), func(c *call) error {
		t, err := c.findTag(c.args[0])
		if err != nil {
			return err
		}
		if err := c.Tags.Rename(c.ctx, t.ID, c.args[1]); err != nil {
			return err
		}
		return c.say(map[string]string{"renamed": t.Name}, "Renamed %s", t.Name)
	})
	var yes bool
	del := o.command("delete TAG", "Remove a tag from everything", cobra.ExactArgs(1), func(c *call) error {
		t, err := c.findTag(c.args[0])
		if err != nil {
			return err
		}
		if err := c.confirm(yes, fmt.Sprintf("Remove the tag %q from all notes and tasks?", t.Name)); err != nil {
			return err
		}
		if err := c.Tags.Delete(c.ctx, t.ID); err != nil {
			return err
		}
		return c.say(map[string]string{"deleted": t.Name}, "Deleted %s", t.Name)
	})
	del.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask")
	return group("tag", "Manage tags", list, rename, del)
}

type hitJSON struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

func searchCommand(o *options) *cobra.Command {
	var limit int
	cmd := o.command("search WORDS...", "Search projects, tasks, notes and tags", cobra.MinimumNArgs(1), func(c *call) error {
		if limit < 1 {
			return errors.New("--limit must be at least 1")
		}
		hits, err := c.Search.Search(c.ctx, strings.Join(c.args, " "), limit)
		if err != nil {
			return err
		}
		out, rows := []hitJSON{}, [][]string{}
		for _, h := range hits {
			j := hitJSON{h.Kind, h.ID, search.Plain(h.Title), strings.Join(strings.Fields(search.Plain(h.Snippet)), " ")}
			out = append(out, j)
			rows = append(rows, []string{j.Kind, shortID(j.ID), j.Title, j.Snippet})
		}
		return c.show(out, func(w io.Writer) { table(w, "No results.", "KIND\tID\tTITLE\tMATCH", rows) })
	})
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "most results to show")
	return cmd
}
