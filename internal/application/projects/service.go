// Package projects coordinates project use cases.
package projects

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
)

// maxSlugAttempts bounds the search for a free slug.
const maxSlugAttempts = 1000

// Service exposes project operations within one workspace.
type Service struct {
	repo        project.Repository
	workspaceID string
	now         func() time.Time
}

// New returns a Service. now supplies the current time.
func New(repo project.Repository, workspaceID string, now func() time.Time) *Service {
	return &Service{repo: repo, workspaceID: workspaceID, now: now}
}

// Create validates and stores a project. Names may repeat; the slug gets a
// numeric suffix when needed. The unique index decides whether a slug is free,
// so concurrent creates cannot collide.
func (s *Service) Create(ctx context.Context, name, description string) (project.Project, error) {
	return s.CreateWith(ctx, func(p *project.Project) { p.Name, p.Description = name, description })
}

// CreateWith is Create with any of the fields filled in by set.
func (s *Service) CreateWith(ctx context.Context, set func(*project.Project)) (project.Project, error) {
	p, err := project.New(s.workspaceID, "new", "", s.now())
	if err != nil {
		return project.Project{}, err
	}
	set(&p)
	if err := p.Validate(); err != nil {
		return project.Project{}, err
	}
	p.Slug = project.Slugify(p.Name)
	base := p.Slug
	for n := 2; n <= maxSlugAttempts; n++ {
		err = s.repo.Create(ctx, p)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, project.ErrSlugTaken) {
			return project.Project{}, fmt.Errorf("create project: %w", err)
		}
		p.Slug = fmt.Sprintf("%s-%d", base, n)
	}
	return project.Project{}, fmt.Errorf("create project %q: %w", p.Name, err)
}

// Edit applies change to a stored project and validates the result.
func (s *Service) Edit(ctx context.Context, id string, change func(*project.Project)) (project.Project, error) {
	p, err := s.repo.Update(ctx, id, func(p *project.Project) error {
		change(p)
		p.UpdatedAt = s.now().UTC()
		return p.Validate()
	})
	if err != nil {
		return p, fmt.Errorf("edit project: %w", err)
	}
	return p, nil
}

// SetArchived archives a project, or restores it to Active.
func (s *Service) SetArchived(ctx context.Context, id string, archived bool) (project.Project, error) {
	return s.Edit(ctx, id, func(p *project.Project) {
		if archived {
			p.SetStatus(project.Archived, s.now())
		} else if p.Status == project.Archived {
			p.SetStatus(project.Active, s.now())
		}
	})
}

// AddSection appends a section to a project.
func (s *Service) AddSection(ctx context.Context, projectID, name string) (project.Section, error) {
	sec, err := project.NewSection(projectID, name, s.now())
	if err != nil {
		return sec, err
	}
	if err := s.repo.CreateSection(ctx, sec); err != nil {
		return sec, fmt.Errorf("add section: %w", err)
	}
	return sec, nil
}

// RenameSection changes a section's name.
func (s *Service) RenameSection(ctx context.Context, id, name string) error {
	name, err := domain.CleanLine("name", name, 120)
	if err != nil {
		return err
	}
	return s.repo.RenameSection(ctx, id, name, s.now())
}

// MoveSection shifts a section by delta places.
func (s *Service) MoveSection(ctx context.Context, id string, delta int) error {
	return s.repo.MoveSection(ctx, id, delta)
}

// DeleteSection removes a section; its tasks stay in the project.
func (s *Service) DeleteSection(ctx context.Context, id string) error {
	return s.repo.DeleteSection(ctx, id)
}

// List returns every project, archived ones included, ordered by name.
func (s *Service) List(ctx context.Context) ([]project.Project, error) {
	ps, err := s.repo.List(ctx, s.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return ps, nil
}
