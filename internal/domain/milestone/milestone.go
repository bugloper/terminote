// Package milestone models dated goals within a project.
package milestone

import (
	"context"
	"time"

	"github.com/bugloper/terminote/internal/domain"
)

// Milestone is a goal that tasks can count towards.
type Milestone struct {
	ID          string
	ProjectID   string
	Name        string
	Description string
	DueDate     *domain.Date
	Position    int
	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// New builds a valid milestone.
func New(projectID, name, description string, due *domain.Date, now time.Time) (Milestone, error) {
	id, err := domain.NewID()
	if err != nil {
		return Milestone{}, err
	}
	m := Milestone{ID: id, ProjectID: projectID, Name: name, Description: description, DueDate: due, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	return m, m.Validate()
}

// Validate cleans the text fields and checks them.
func (m *Milestone) Validate() (err error) {
	if m.Name, err = domain.CleanLine("name", m.Name, 120); err != nil {
		return err
	}
	m.Description, err = domain.CleanText("description", m.Description, 4000)
	return err
}

// Repository persists milestones.
type Repository interface {
	Create(ctx context.Context, m Milestone) error
	List(ctx context.Context, workspaceID string) ([]Milestone, error)
	Update(ctx context.Context, id string, change func(*Milestone) error) (Milestone, error)
	Delete(ctx context.Context, id string) error
}
