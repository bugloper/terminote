// Package notes coordinates note, daily note and attachment use cases.
package notes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/tag"
)

// Service exposes note operations within one workspace.
type Service struct {
	repo          note.Repository
	workspaceID   string
	dailyTemplate string
	now           func() time.Time
}

// New returns a Service. dailyTemplate may contain {{date}} and {{weekday}}.
func New(repo note.Repository, workspaceID, dailyTemplate string, now func() time.Time) *Service {
	return &Service{repo, workspaceID, dailyTemplate, now}
}

// Create validates and stores a note.
func (s *Service) Create(ctx context.Context, title, projectID, content string, tags []string) (note.Note, error) {
	n, err := note.New(s.workspaceID, projectID, title, content, tags, s.now())
	if err != nil {
		return n, err
	}
	if err := s.repo.Create(ctx, n); err != nil {
		return n, fmt.Errorf("create note: %w", err)
	}
	return n, nil
}

// Get returns a note with its content.
func (s *Service) Get(ctx context.Context, id string) (note.Note, error) { return s.repo.Get(ctx, id) }

// List returns notes without content, most recently updated first.
func (s *Service) List(ctx context.Context) ([]note.Note, error) {
	return s.repo.List(ctx, s.workspaceID)
}

// ListFull returns notes with content.
func (s *Service) ListFull(ctx context.Context) ([]note.Note, error) {
	return s.repo.ListFull(ctx, s.workspaceID)
}

// Daily returns the note for day d, creating it from the template if needed.
func (s *Service) Daily(ctx context.Context, d domain.Date) (note.Note, error) {
	n, err := s.repo.Daily(ctx, s.workspaceID, d)
	if !errors.Is(err, domain.ErrNotFound) {
		return n, err
	}
	content := strings.NewReplacer("{{date}}", d.String(), "{{weekday}}", d.Weekday().String()).Replace(s.dailyTemplate)
	if n, err = note.New(s.workspaceID, "", d.String(), content, nil, s.now()); err != nil {
		return n, err
	}
	n.DailyDate = &d
	err = s.repo.Create(ctx, n)
	if errors.Is(err, domain.ErrConflict) { // created by another process just now
		return s.repo.Daily(ctx, s.workspaceID, d)
	}
	return n, err
}

// Saved describes where edited content ended up.
type Saved struct {
	Note note.Note
	// Copied means the original had changed or was deleted in the meantime, so
	// the content was stored in a new note instead of overwriting anything.
	Copied bool
}

// Save stores content that was edited starting from the given revision.
func (s *Service) Save(ctx context.Context, n note.Note, content string) (Saved, error) {
	content = note.CleanContent(content)
	rev, err := s.repo.SaveContent(ctx, n.ID, content, n.Revision, s.now())
	if err == nil {
		n.Content, n.Revision = content, rev
		return Saved{Note: n}, nil
	}
	if !errors.Is(err, domain.ErrConflict) {
		return Saved{}, fmt.Errorf("save note: %w", err)
	}
	current, err := s.repo.Get(ctx, n.ID)
	if err == nil && current.Content == content {
		return Saved{Note: current}, nil // the same text; nothing to protect
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Saved{}, fmt.Errorf("save note: %w", err)
	}
	title := note.CleanTitle(fmt.Sprintf("%s (conflict %s)", n.Title, s.now().Format("2006-01-02 15.04.05")))
	projectID := n.ProjectID
	if err != nil {
		projectID = "" // the project may be gone too
	}
	c, err := s.Create(ctx, title, projectID, content, n.Tags)
	return Saved{Note: c, Copied: true}, err
}

// Edit changes a note's properties, not its content.
func (s *Service) Edit(ctx context.Context, id string, change func(*note.Note)) (note.Note, error) {
	n, err := s.repo.Update(ctx, id, func(n *note.Note) error {
		change(n)
		n.UpdatedAt = s.now().UTC()
		return n.Validate()
	})
	if err != nil {
		return n, fmt.Errorf("edit note: %w", err)
	}
	return n, nil
}

// SetArchived archives or restores a note.
func (s *Service) SetArchived(ctx context.Context, id string, archived bool) (note.Note, error) {
	return s.Edit(ctx, id, func(n *note.Note) {
		n.ArchivedAt = nil
		if archived {
			now := s.now().UTC()
			n.ArchivedAt = &now
		}
	})
}

// Delete removes a note, its attachments and its outgoing links.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete note: %w", err)
	}
	return nil
}

// Links returns every link between notes.
func (s *Service) Links(ctx context.Context) ([]note.Link, error) {
	return s.repo.Links(ctx, s.workspaceID)
}

// Imported is a Markdown document read from outside.
type Imported struct {
	ID        string // set when the file came from an export
	Title     string
	Content   string
	Tags      []string
	DailyDate *domain.Date
}

// Import stores documents in one transaction. A document whose id is already
// known is skipped, and a day that already has a note is not replaced.
func (s *Service) Import(ctx context.Context, docs []Imported) (added, skipped int, err error) {
	existing, err := s.List(ctx)
	if err != nil {
		return 0, 0, err
	}
	ids, days := map[string]bool{}, map[domain.Date]bool{}
	for _, n := range existing {
		ids[n.ID] = true
		if n.DailyDate != nil {
			days[*n.DailyDate] = true
		}
	}
	var fresh []note.Note
	for _, d := range docs {
		if d.ID != "" && ids[d.ID] {
			skipped++
			continue
		}
		n, err := note.New(s.workspaceID, "", note.CleanTitle(d.Title), d.Content, lenientTags(d.Tags), s.now())
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %w", d.Title, err)
		}
		if d.ID != "" {
			if n.ID, err = domain.ParseID(d.ID); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", d.Title, err)
			}
			ids[d.ID] = true
		}
		if d.DailyDate != nil && !days[*d.DailyDate] {
			n.DailyDate = d.DailyDate
			days[*d.DailyDate] = true
		}
		fresh = append(fresh, n)
	}
	if err := s.repo.Create(ctx, fresh...); err != nil {
		return 0, 0, fmt.Errorf("import notes: %w", err)
	}
	return len(fresh), skipped, nil
}

// lenientTags adapts tags from other programs, which may allow spaces.
func lenientTags(names []string) []string {
	var out []string
	for _, n := range names {
		if c, err := tag.Clean(strings.Join(strings.Fields(strings.ReplaceAll(n, ",", " ")), "-")); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// Attach stores a file with a note.
func (s *Service) Attach(ctx context.Context, noteID, name string, data []byte) (note.Attachment, error) {
	if len(data) > note.MaxAttachment {
		return note.Attachment{}, &domain.ValidationError{Field: "attachment", Message: fmt.Sprintf("must be at most %d MB", note.MaxAttachment>>20)}
	}
	name, err := domain.CleanLine("name", name, 255)
	if err != nil {
		return note.Attachment{}, err
	}
	id, err := domain.NewID()
	if err != nil {
		return note.Attachment{}, err
	}
	if data == nil {
		data = []byte{} // an empty file, not NULL
	}
	a := note.Attachment{ID: id, NoteID: noteID, Name: name, Size: len(data), CreatedAt: s.now().UTC()}
	return a, s.repo.Attach(ctx, a, data)
}

// Attachments lists every attachment without its data.
func (s *Service) Attachments(ctx context.Context) ([]note.Attachment, error) {
	return s.repo.Attachments(ctx, s.workspaceID)
}

// AttachmentData returns an attachment and its bytes.
func (s *Service) AttachmentData(ctx context.Context, id string) (note.Attachment, []byte, error) {
	return s.repo.AttachmentData(ctx, id)
}

// DeleteAttachment removes an attachment.
func (s *Service) DeleteAttachment(ctx context.Context, id string) error {
	return s.repo.DeleteAttachment(ctx, id)
}
