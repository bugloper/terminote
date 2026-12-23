package cli

import (
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
)

// The types here are the stable scripting format, independent of the domain
// types. Fields may be added but not renamed.

type projectJSON struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description"`
	Color       string     `json:"color"`
	Status      string     `json:"status"`
	Priority    int        `json:"priority"`
	StartDate   *string    `json:"start_date"`
	DueDate     *string    `json:"due_date"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ArchivedAt  *time.Time `json:"archived_at"`
}

type taskJSON struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	Priority    int        `json:"priority"`
	Project     *string    `json:"project"` // slug
	ParentID    *string    `json:"parent_id"`
	StartDate   *string    `json:"start_date"`
	DueDate     *string    `json:"due_date"`
	Tags        []string   `json:"tags"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	CompletedAt *time.Time `json:"completed_at"`
}

type noteJSON struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Project    *string    `json:"project"` // slug
	DailyDate  *string    `json:"daily_date"`
	Tags       []string   `json:"tags"`
	Content    *string    `json:"content,omitempty"` // left out of lists
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	ArchivedAt *time.Time `json:"archived_at"`
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func dateString(d *domain.Date) *string {
	if d == nil {
		return nil
	}
	return optional(d.String())
}

func projectToJSON(p project.Project) projectJSON {
	return projectJSON{
		ID: p.ID, Name: p.Name, Slug: p.Slug, Description: p.Description, Color: p.Color,
		Status: string(p.Status), Priority: int(p.Priority),
		StartDate: dateString(p.StartDate), DueDate: dateString(p.DueDate),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ArchivedAt: p.ArchivedAt,
	}
}

func taskToJSON(t task.Task, slug string) taskJSON {
	return taskJSON{
		ID: t.ID, Title: t.Title, Description: t.Description, Status: string(t.Status), Priority: int(t.Priority),
		Project: optional(slug), ParentID: optional(t.ParentID), StartDate: dateString(t.StartDate), DueDate: dateString(t.DueDate),
		Tags: append([]string{}, t.Tags...), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, CompletedAt: t.CompletedAt,
	}
}

func noteToJSON(n note.Note, slug string) noteJSON {
	return noteJSON{
		ID: n.ID, Title: n.Title, Project: optional(slug), DailyDate: dateString(n.DailyDate), Tags: append([]string{}, n.Tags...),
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, ArchivedAt: n.ArchivedAt,
	}
}

func noteWithContent(n note.Note, slug string) noteJSON {
	j := noteToJSON(n, slug)
	j.Content = &n.Content
	return j
}
