// Package project models projects and their lifecycle.
package project

import (
	"context"
	"errors"
	"slices"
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
)

// Colors are the palette names a project may use; the first is the default.
var Colors = []string{"blue", "green", "amber", "red", "violet", "teal", "gray"}

// Statuses lists the lifecycle in order. Archived is reached by archiving.
var Statuses = []Status{Planning, Active, OnHold, Completed, Archived}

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
	id, err := domain.NewID()
	if err != nil {
		return Project{}, err
	}
	now = now.UTC()
	p := Project{
		ID: id, WorkspaceID: workspaceID, Name: name, Description: description,
		Color: Colors[0], Status: Planning, CreatedAt: now, UpdatedAt: now,
	}
	if err := p.Validate(); err != nil {
		return Project{}, err
	}
	p.Slug = Slugify(p.Name)
	return p, nil
}

// Validate cleans the text fields and checks every rule.
func (p *Project) Validate() (err error) {
	if p.Name, err = domain.CleanLine("name", p.Name, maxName); err != nil {
		return err
	}
	if p.Description, err = domain.CleanText("description", p.Description, maxDescription); err != nil {
		return err
	}
	if !slices.Contains(Colors, p.Color) {
		return &domain.ValidationError{Field: "color", Message: "must be one of " + strings.Join(Colors, ", ")}
	}
	if !slices.Contains(Statuses, p.Status) {
		return &domain.ValidationError{Field: "status", Message: "is not a project status"}
	}
	return domain.CheckRange(p.StartDate, p.DueDate)
}

// SetStatus changes the status and keeps ArchivedAt consistent with it.
func (p *Project) SetStatus(s Status, now time.Time) {
	if s == Archived && p.ArchivedAt == nil {
		now = now.UTC()
		p.ArchivedAt = &now
	}
	if s != Archived {
		p.ArchivedAt = nil
	}
	p.Status = s
}

// ParseStatus reads a status name in either its stored or displayed form.
func ParseStatus(s string) (Status, error) {
	for _, st := range Statuses {
		if strings.EqualFold(s, string(st)) || strings.EqualFold(s, st.Label()) {
			return st, nil
		}
	}
	return "", &domain.ValidationError{Field: "status", Message: "must be planning, active, on_hold, completed or archived"}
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

// Section groups tasks within a project.
type Section struct {
	ID        string
	ProjectID string
	Name      string
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewSection builds a valid section. The repository assigns its position.
func NewSection(projectID, name string, now time.Time) (Section, error) {
	name, err := domain.CleanLine("name", name, maxName)
	if err != nil {
		return Section{}, err
	}
	id, err := domain.NewID()
	if err != nil {
		return Section{}, err
	}
	return Section{ID: id, ProjectID: projectID, Name: name, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}

// Repository persists projects and their sections.
type Repository interface {
	// Create stores p, or returns ErrSlugTaken.
	Create(ctx context.Context, p Project) error
	// List returns every project in the workspace, archived ones included,
	// ordered by name.
	List(ctx context.Context, workspaceID string) ([]Project, error)
	// Update applies change to the stored project in one transaction.
	Update(ctx context.Context, id string, change func(*Project) error) (Project, error)

	CreateSection(ctx context.Context, s Section) error
	ListSections(ctx context.Context, workspaceID string) ([]Section, error)
	RenameSection(ctx context.Context, id, name string, now time.Time) error
	// MoveSection shifts a section by delta places among its siblings.
	MoveSection(ctx context.Context, id string, delta int) error
	// DeleteSection keeps the section's tasks in the project.
	DeleteSection(ctx context.Context, id string) error
}
