// Package project models projects and their lifecycle.
package project

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/bugloper/terminote/internal/domain"
)

// ErrSlugTaken reports that another project in the workspace uses the slug.
var ErrSlugTaken = errors.New("project slug already in use")

const (
	maxName        = 120
	maxDescription = 4000
	defaultColor   = "blue"
)

// Status is a stage in the project lifecycle.
type Status string

const (
	Planning  Status = "planning"
	Active    Status = "active"
	OnHold    Status = "on_hold"
	Completed Status = "completed"
	Archived  Status = "archived"
)

// Label is the human-readable form.
func (s Status) Label() string {
	switch s {
	case Planning:
		return "Planning"
	case Active:
		return "Active"
	case OnHold:
		return "On Hold"
	case Completed:
		return "Completed"
	case Archived:
		return "Archived"
	default:
		return string(s)
	}
}

// Project groups related tasks and notes.
type Project struct {
	ID          string
	WorkspaceID string
	Name        string
	Slug        string
	Description string
	Color       string // a palette name; the theme decides the actual colour
	Status      Status
	Priority    domain.Priority
	StartDate   *domain.Date
	DueDate     *domain.Date
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

// New builds a valid project in the Planning stage.
func New(workspaceID, name, description string, now time.Time) (Project, error) {
	name, err := domain.CleanLine("name", name, maxName)
	if err != nil {
		return Project{}, err
	}
	description, err = domain.CleanText("description", description, maxDescription)
	if err != nil {
		return Project{}, err
	}
	id, err := domain.NewID()
	if err != nil {
		return Project{}, err
	}
	now = now.UTC()
	return Project{
		ID: id, WorkspaceID: workspaceID, Name: name, Slug: Slugify(name),
		Description: description, Color: defaultColor, Status: Planning,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

// Slugify derives a shell-friendly identifier. Letters of every script are
// kept (with their combining marks) so non-Latin names stay recognisable.
func Slugify(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r) && b.Len() > 0 && !gap:
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(r)
		case r == '\'' || r == '’':
			// "Sam's" reads better as "sams" than "sam-s".
		default:
			gap = true
		}
	}
	if b.Len() == 0 {
		return "project"
	}
	return b.String()
}

// Repository persists projects.
type Repository interface {
	// Create stores p, or returns ErrSlugTaken.
	Create(ctx context.Context, p Project) error
	// List returns every project in the workspace, archived ones included,
	// ordered by name.
	List(ctx context.Context, workspaceID string) ([]Project, error)
}
