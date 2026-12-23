// Package projects coordinates project use cases.
package projects

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	p, err := project.New(s.workspaceID, name, description, s.now())
	if err != nil {
		return project.Project{}, err
	}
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
	return project.Project{}, fmt.Errorf("create project %q: %w", name, err)
}

// List returns every project, archived ones included, ordered by name.
func (s *Service) List(ctx context.Context) ([]project.Project, error) {
	ps, err := s.repo.List(ctx, s.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return ps, nil
}
