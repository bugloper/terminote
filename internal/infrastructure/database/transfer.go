package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/bugloper/terminote/internal/application/backup"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// ArchiveFormat is the version of the JSON export format.
const ArchiveFormat = 1

// Archive is a complete workspace. Links are left out: they follow from content.
type Archive struct {
	Format      int                  `json:"terminote_export"`
	Workspace   sqlcgen.Workspace    `json:"workspace"`
	Projects    []sqlcgen.Project    `json:"projects"`
	Sections    []sqlcgen.Section    `json:"sections"`
	Milestones  []sqlcgen.Milestone  `json:"milestones"`
	Tasks       []TaskRecord         `json:"tasks"`
	Notes       []NoteRecord         `json:"notes"`
	Attachments []sqlcgen.Attachment `json:"attachments"`
}

// TaskRecord is a task with its tag names.
type TaskRecord struct {
	sqlcgen.Task
	Tags []string `json:"tags"`
}

// NoteRecord is a note with its tag names.
type NoteRecord struct {
	sqlcgen.Note
	Tags []string `json:"tags"`
}

// BackupStore implements backup.Store.
type BackupStore struct{ db *sql.DB }

// NewBackupStore returns a store backed by db.
func NewBackupStore(db *sql.DB) *BackupStore { return &BackupStore{db} }

var _ backup.Store = (*BackupStore)(nil)

// Snapshot implements backup.Store.
func (r *BackupStore) Snapshot(ctx context.Context, path string) error {
	return Snapshot(ctx, r.db, path)
}

// Restore implements backup.Store.
func (r *BackupStore) Restore(ctx context.Context, path string) error {
	return Restore(ctx, r.db, path)
}

// Export writes the workspace as JSON.
func (r *BackupStore) Export(ctx context.Context, w io.Writer) error {
	a := Archive{Format: ArchiveFormat}
	err := inTx(ctx, r.db, func(q *sqlcgen.Queries) (err error) {
		if a.Workspace, err = q.GetFirstWorkspace(ctx); err != nil {
			return err
		}
		id := a.Workspace.ID
		if a.Projects, err = q.ListProjects(ctx, id); err != nil {
			return err
		}
		if a.Sections, err = q.ListSections(ctx, id); err != nil {
			return err
		}
		if a.Milestones, err = q.ListMilestones(ctx, id); err != nil {
			return err
		}
		tasks, err := q.ListTasks(ctx, id)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			tags, err := q.TagsOfTask(ctx, t.ID)
			if err != nil {
				return err
			}
			a.Tasks = append(a.Tasks, TaskRecord{t, tags})
		}
		notes, err := q.ListNotes(ctx, id)
		if err != nil {
			return err
		}
		for _, n := range notes {
			tags, err := q.TagsOfNote(ctx, n.ID)
			if err != nil {
				return err
			}
			a.Notes = append(a.Notes, NoteRecord{n, tags})
		}
		headers, err := q.ListAttachmentHeaders(ctx, id)
		if err != nil {
			return err
		}
		for _, h := range headers {
			full, err := q.GetAttachment(ctx, h.ID)
			if err != nil {
				return err
			}
			a.Attachments = append(a.Attachments, full)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read workspace: %w", err)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(a)
}

// Import adds an exported workspace to this one in a single transaction.
// Records whose id already exists are skipped. Clashing slugs get a suffix, and
// a second daily note for the same day becomes an ordinary note.
func (r *BackupStore) Import(ctx context.Context, src io.Reader) (rep backup.Report, err error) {
	var a Archive
	if err := json.NewDecoder(src).Decode(&a); err != nil {
		return rep, fmt.Errorf("read export: %w", err)
	}
	if a.Format != ArchiveFormat {
		return rep, fmt.Errorf("unsupported export format %d (expected %d)", a.Format, ArchiveFormat)
	}
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		ws, err := q.GetFirstWorkspace(ctx)
		if err != nil {
			return err
		}
		im := importer{ctx: ctx, q: q, workspaceID: ws.ID, report: &rep}
		return im.run(a)
	})
	if err != nil {
		return backup.Report{}, fmt.Errorf("nothing was imported: %w", err)
	}
	return rep, nil
}

type importer struct {
	ctx         context.Context
	q           *sqlcgen.Queries
	workspaceID string
	report      *backup.Report
}

func exists[T any](_ T, err error) (bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (im importer) run(a Archive) error {
	for _, step := range []func(Archive) error{im.projects, im.sections, im.milestones, im.tasks, im.notes, im.attachments} {
		if err := step(a); err != nil {
			return err
		}
	}
	return nil
}

// Each record goes through the same domain checks as one made in the app, so a
// damaged or hand-edited file cannot store something the app cannot load.

func (im importer) projects(a Archive) error {
	for _, row := range a.Projects {
		if found, err := exists(im.q.GetProject(im.ctx, row.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			continue
		}
		var r reader
		p := toProject(&r, row)
		if err := errors.Join(r.err, p.Validate(), checkID(p.ID)); err != nil {
			return fmt.Errorf("project %q: %w", row.Name, err)
		}
		row.Name, row.Description, row.WorkspaceID = p.Name, p.Description, im.workspaceID
		base := project.Slugify(row.Slug)
		row.Slug = base
		for n := 2; ; n++ {
			err := im.q.CreateProject(im.ctx, sqlcgen.CreateProjectParams(row))
			if err == nil {
				break
			}
			if !isUnique(err) || n > 1000 {
				return fmt.Errorf("project %q: %w", row.Name, err)
			}
			row.Slug = fmt.Sprintf("%s-%d", base, n)
		}
		im.report.Projects++
	}
	return nil
}

func (im importer) sections(a Archive) error {
	for _, row := range a.Sections {
		if found, err := exists(im.q.GetSection(im.ctx, row.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			continue
		}
		var r reader
		toSection(&r, row)
		name, err := domain.CleanLine("name", row.Name, 120)
		if err := errors.Join(r.err, err, checkID(row.ID)); err != nil {
			return fmt.Errorf("section %q: %w", row.Name, err)
		}
		row.Name = name
		if err := im.q.CreateSection(im.ctx, sqlcgen.CreateSectionParams(row)); err != nil {
			return fmt.Errorf("section %q: %w", row.Name, err)
		}
	}
	return nil
}

func (im importer) milestones(a Archive) error {
	for _, row := range a.Milestones {
		if found, err := exists(im.q.GetMilestone(im.ctx, row.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			continue
		}
		var r reader
		m := toMilestone(&r, row)
		if err := errors.Join(r.err, m.Validate(), checkID(row.ID)); err != nil {
			return fmt.Errorf("milestone %q: %w", row.Name, err)
		}
		row.Name, row.Description = m.Name, m.Description
		if err := im.q.CreateMilestone(im.ctx, sqlcgen.CreateMilestoneParams(row)); err != nil {
			return fmt.Errorf("milestone %q: %w", row.Name, err)
		}
	}
	return nil
}

// tasks inserts parents before their subtasks, whatever the order in the file.
func (im importer) tasks(a Archive) error {
	pending := map[string]TaskRecord{}
	for _, t := range a.Tasks {
		pending[t.ID] = t
	}
	var insert func(TaskRecord) error
	insert = func(rec TaskRecord) error {
		if _, waiting := pending[rec.ID]; !waiting {
			return nil // done, or part of a cycle that the foreign key rejects
		}
		delete(pending, rec.ID)
		if rec.ParentID != nil {
			if parent, ok := pending[*rec.ParentID]; ok {
				if err := insert(parent); err != nil {
					return err
				}
			}
		}
		if found, err := exists(im.q.GetTask(im.ctx, rec.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			return nil
		}
		var r reader
		t := toTask(&r, rec.Task)
		t.Tags, t.WorkspaceID = rec.Tags, im.workspaceID
		if err := errors.Join(r.err, t.Validate(), checkID(t.ID)); err != nil {
			return fmt.Errorf("task %q: %w", rec.Title, err)
		}
		rec.Title, rec.Description, rec.WorkspaceID = t.Title, t.Description, im.workspaceID
		if err := im.q.CreateTask(im.ctx, sqlcgen.CreateTaskParams(rec.Task)); err != nil {
			return fmt.Errorf("task %q: %w", rec.Title, err)
		}
		im.report.Tasks++
		return setTaskTags(im.ctx, im.q, t)
	}
	for _, t := range a.Tasks {
		if err := insert(t); err != nil {
			return err
		}
	}
	return nil
}

func (im importer) notes(a Archive) error {
	for _, rec := range a.Notes {
		if found, err := exists(im.q.GetNote(im.ctx, rec.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			continue
		}
		var r reader
		n := toNote(&r, rec.Note)
		n.Tags, n.WorkspaceID, n.Content = rec.Tags, im.workspaceID, note.CleanContent(n.Content)
		n.Revision = max(1, n.Revision)
		if err := errors.Join(r.err, n.Validate(), checkID(n.ID)); err != nil {
			return fmt.Errorf("note %q: %w", rec.Title, err)
		}
		if n.DailyDate != nil {
			taken, err := exists(im.q.GetDailyNote(im.ctx, sqlcgen.GetDailyNoteParams{WorkspaceID: im.workspaceID, DailyDate: rec.DailyDate}))
			if err != nil {
				return err
			}
			if taken {
				n.DailyDate = nil
				n.Title += " (imported)"
			}
		}
		if err := createNote(im.ctx, im.q, n); err != nil {
			return fmt.Errorf("note %q: %w", rec.Title, err)
		}
		im.report.Notes++
	}
	return nil
}

func (im importer) attachments(a Archive) error {
	for _, row := range a.Attachments {
		if found, err := exists(im.q.GetAttachment(im.ctx, row.ID)); err != nil {
			return err
		} else if found {
			im.report.Skipped++
			continue
		}
		var r reader
		r.time(row.CreatedAt)
		name, err := domain.CleanLine("name", row.Name, 255)
		if err := errors.Join(r.err, err, checkID(row.ID)); err != nil {
			return fmt.Errorf("attachment %q: %w", row.Name, err)
		}
		row.Name, row.Size = name, int64(len(row.Data))
		if row.Data == nil {
			row.Data = []byte{}
		}
		if err := im.q.CreateAttachment(im.ctx, sqlcgen.CreateAttachmentParams(row)); err != nil {
			return fmt.Errorf("attachment %q: %w", row.Name, err)
		}
	}
	return nil
}

func checkID(id string) error {
	_, err := domain.ParseID(id)
	return err
}
