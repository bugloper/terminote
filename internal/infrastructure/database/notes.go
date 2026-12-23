package database

import (
	"context"
	"database/sql"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// NoteRepository implements note.Repository.
type NoteRepository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewNoteRepository returns a repository backed by db.
func NewNoteRepository(db *sql.DB) *NoteRepository { return &NoteRepository{db, sqlcgen.New(db)} }

var _ note.Repository = (*NoteRepository)(nil)

func toNote(r *reader, n sqlcgen.Note) note.Note {
	return note.Note{
		ID: n.ID, WorkspaceID: n.WorkspaceID, ProjectID: deref(n.ProjectID), Title: n.Title, Content: n.Content,
		DailyDate: r.optDate(n.DailyDate), Revision: int(n.Revision),
		CreatedAt: r.time(n.CreatedAt), UpdatedAt: r.time(n.UpdatedAt), ArchivedAt: r.optTime(n.ArchivedAt),
	}
}

func (r *NoteRepository) Create(ctx context.Context, ns ...note.Note) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		for _, n := range ns {
			if err := createNote(ctx, q, n); err != nil {
				return err
			}
		}
		return nil
	})
}

func createNote(ctx context.Context, q *sqlcgen.Queries, n note.Note) error {
	err := q.CreateNote(ctx, sqlcgen.CreateNoteParams{
		ID: n.ID, WorkspaceID: n.WorkspaceID, ProjectID: optID(n.ProjectID), Title: n.Title, Content: n.Content,
		DailyDate: formatOptDate(n.DailyDate), CreatedAt: formatTime(n.CreatedAt), UpdatedAt: formatTime(n.UpdatedAt),
		ArchivedAt: formatOptTime(n.ArchivedAt), Revision: int64(n.Revision),
	})
	if isUnique(err) {
		return domain.ErrConflict // the day already has a note
	}
	if err != nil {
		return err
	}
	if err := setNoteTags(ctx, q, n); err != nil {
		return err
	}
	if err := setLinks(ctx, q, n.ID, n.Content); err != nil {
		return err
	}
	return q.ResolveNoteLinks(ctx, n.Title)
}

func setNoteTags(ctx context.Context, q *sqlcgen.Queries, n note.Note) error {
	if err := q.ClearNoteTags(ctx, n.ID); err != nil {
		return err
	}
	for _, name := range n.Tags {
		id, err := ensureTag(ctx, q, n.WorkspaceID, name, n.UpdatedAt)
		if err != nil {
			return err
		}
		if err := q.AddNoteTag(ctx, sqlcgen.AddNoteTagParams{NoteID: n.ID, TagID: id}); err != nil {
			return err
		}
	}
	return nil
}

func setLinks(ctx context.Context, q *sqlcgen.Queries, id, content string) error {
	if err := q.ClearNoteLinks(ctx, id); err != nil {
		return err
	}
	for _, title := range note.LinkTitles(content) {
		if err := q.AddNoteLink(ctx, sqlcgen.AddNoteLinkParams{SourceNoteID: id, TargetTitle: title}); err != nil {
			return err
		}
		if err := q.ResolveNoteLinks(ctx, title); err != nil {
			return err
		}
	}
	return nil
}

func getNote(ctx context.Context, q *sqlcgen.Queries, row sqlcgen.Note, err error) (note.Note, error) {
	n, err := convertOne(row, err, toNote)
	if err != nil {
		return n, err
	}
	n.Tags, err = q.TagsOfNote(ctx, n.ID)
	return n, err
}

func (r *NoteRepository) Get(ctx context.Context, id string) (n note.Note, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, getErr := q.GetNote(ctx, id)
		n, err = getNote(ctx, q, row, getErr)
		return err
	})
	return n, err
}

func (r *NoteRepository) Daily(ctx context.Context, workspaceID string, d domain.Date) (n note.Note, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, getErr := q.GetDailyNote(ctx, sqlcgen.GetDailyNoteParams{WorkspaceID: workspaceID, DailyDate: formatOptDate(&d)})
		n, err = getNote(ctx, q, row, getErr)
		return err
	})
	return n, err
}

func (r *NoteRepository) List(ctx context.Context, workspaceID string) ([]note.Note, error) {
	return r.list(ctx, workspaceID, func(q *sqlcgen.Queries) ([]note.Note, error) {
		rows, err := q.ListNoteHeaders(ctx, workspaceID)
		return convertAll(rows, err, func(r *reader, h sqlcgen.ListNoteHeadersRow) note.Note {
			return toNote(r, sqlcgen.Note{ID: h.ID, WorkspaceID: h.WorkspaceID, ProjectID: h.ProjectID, Title: h.Title,
				DailyDate: h.DailyDate, CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt, ArchivedAt: h.ArchivedAt, Revision: h.Revision})
		})
	})
}

func (r *NoteRepository) ListFull(ctx context.Context, workspaceID string) ([]note.Note, error) {
	return r.list(ctx, workspaceID, func(q *sqlcgen.Queries) ([]note.Note, error) {
		rows, err := q.ListNotes(ctx, workspaceID)
		return convertAll(rows, err, toNote)
	})
}

func (r *NoteRepository) list(ctx context.Context, workspaceID string, load func(*sqlcgen.Queries) ([]note.Note, error)) (out []note.Note, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		if out, err = load(q); err != nil {
			return err
		}
		pairs, err := q.ListNoteTags(ctx, workspaceID)
		if err != nil {
			return err
		}
		tags := map[string][]string{}
		for _, p := range pairs {
			tags[p.NoteID] = append(tags[p.NoteID], p.Name)
		}
		for i := range out {
			out[i].Tags = tags[out[i].ID]
		}
		return nil
	})
	return out, err
}

func (r *NoteRepository) SaveContent(ctx context.Context, id, content string, revision int, now time.Time) (int, error) {
	err := inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		return saveContent(ctx, q, id, content, revision, now)
	})
	return revision + 1, err
}

func saveContent(ctx context.Context, q *sqlcgen.Queries, id, content string, revision int, now time.Time) error {
	n, err := q.UpdateNoteContent(ctx, sqlcgen.UpdateNoteContentParams{
		Content: content, UpdatedAt: formatTime(now), ID: id, Revision: int64(revision)})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrConflict // edited or deleted meanwhile
	}
	return setLinks(ctx, q, id, content)
}

func (r *NoteRepository) Update(ctx context.Context, id string, change func(*note.Note) error) (n note.Note, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, getErr := q.GetNote(ctx, id)
		if n, err = getNote(ctx, q, row, getErr); err != nil {
			return err
		}
		oldTitle := n.Title
		if err := change(&n); err != nil {
			return err
		}
		if err := q.UpdateNote(ctx, sqlcgen.UpdateNoteParams{ProjectID: optID(n.ProjectID), Title: n.Title,
			ArchivedAt: formatOptTime(n.ArchivedAt), UpdatedAt: formatTime(n.UpdatedAt), ID: id}); err != nil {
			return err
		}
		if err := setNoteTags(ctx, q, n); err != nil {
			return err
		}
		if n.Title == oldTitle {
			return nil
		}
		linking, err := q.ListLinkingNotes(ctx, &id)
		if err != nil {
			return err
		}
		for _, l := range linking {
			content := note.RenameLinks(l.Content, oldTitle, n.Title)
			if err := saveContent(ctx, q, l.ID, content, int(l.Revision), n.UpdatedAt); err != nil {
				return err
			}
		}
		if err := q.ResolveNoteLinks(ctx, oldTitle); err != nil {
			return err
		}
		return q.ResolveNoteLinks(ctx, n.Title)
	})
	return n, err
}

func (r *NoteRepository) Delete(ctx context.Context, id string) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, err := q.GetNote(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if _, err := q.DeleteNote(ctx, id); err != nil {
			return err
		}
		return q.ResolveNoteLinks(ctx, row.Title) // another note may share the title
	})
}

func (r *NoteRepository) Links(ctx context.Context, workspaceID string) ([]note.Link, error) {
	rows, err := r.q.ListNoteLinks(ctx, workspaceID)
	return convertAll(rows, err, func(_ *reader, l sqlcgen.NoteLink) note.Link {
		return note.Link{SourceID: l.SourceNoteID, TargetTitle: l.TargetTitle, TargetID: deref(l.TargetNoteID)}
	})
}

func (r *NoteRepository) Attach(ctx context.Context, a note.Attachment, data []byte) error {
	return r.q.CreateAttachment(ctx, sqlcgen.CreateAttachmentParams{ID: a.ID, NoteID: a.NoteID, Name: a.Name,
		Size: int64(len(data)), Data: data, CreatedAt: formatTime(a.CreatedAt)})
}

func (r *NoteRepository) Attachments(ctx context.Context, workspaceID string) ([]note.Attachment, error) {
	rows, err := r.q.ListAttachmentHeaders(ctx, workspaceID)
	return convertAll(rows, err, func(r *reader, a sqlcgen.ListAttachmentHeadersRow) note.Attachment {
		return note.Attachment{ID: a.ID, NoteID: a.NoteID, Name: a.Name, Size: int(a.Size), CreatedAt: r.time(a.CreatedAt)}
	})
}

func (r *NoteRepository) AttachmentData(ctx context.Context, id string) (note.Attachment, []byte, error) {
	row, err := r.q.GetAttachment(ctx, id)
	a, err := convertOne(row, err, func(r *reader, a sqlcgen.Attachment) note.Attachment {
		return note.Attachment{ID: a.ID, NoteID: a.NoteID, Name: a.Name, Size: int(a.Size), CreatedAt: r.time(a.CreatedAt)}
	})
	return a, row.Data, err
}

func (r *NoteRepository) DeleteAttachment(ctx context.Context, id string) error {
	return deleted(r.q.DeleteAttachment(ctx, id))
}
