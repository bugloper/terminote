// Package milestones coordinates milestone use cases.
package milestones

import (
	"context"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/milestone"
)

// Service exposes milestone operations.
type Service struct {
	repo milestone.Repository
	now  func() time.Time
}

// New returns a Service. now supplies the current time.
func New(repo milestone.Repository, now func() time.Time) *Service { return &Service{repo, now} }

// Create adds a milestone to a project.
func (s *Service) Create(ctx context.Context, projectID, name, description string, due *domain.Date) (milestone.Milestone, error) {
	m, err := milestone.New(projectID, name, description, due, s.now())
	if err != nil {
		return m, err
	}
	return m, s.repo.Create(ctx, m)
}

// Edit applies change and validates the result.
func (s *Service) Edit(ctx context.Context, id string, change func(*milestone.Milestone)) error {
	_, err := s.repo.Update(ctx, id, func(m *milestone.Milestone) error {
		change(m)
		m.UpdatedAt = s.now().UTC()
		return m.Validate()
	})
	return err
}

// Toggle marks a milestone reached, or not reached.
func (s *Service) Toggle(ctx context.Context, id string) error {
	return s.Edit(ctx, id, func(m *milestone.Milestone) {
		if m.CompletedAt != nil {
			m.CompletedAt = nil
			return
		}
		now := s.now().UTC()
		m.CompletedAt = &now
	})
}

// Delete removes a milestone; its tasks stay.
func (s *Service) Delete(ctx context.Context, id string) error { return s.repo.Delete(ctx, id) }
