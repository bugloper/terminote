// Package tasks coordinates task use cases.
package tasks

import (
	"context"
	"fmt"
	"time"

	"github.com/bugloper/terminote/internal/domain/task"
)

// Service exposes task operations within one workspace.
type Service struct {
	repo        task.Repository
	workspaceID string
	now         func() time.Time
}

// New returns a Service. now supplies the current time.
func New(repo task.Repository, workspaceID string, now func() time.Time) *Service {
	return &Service{repo, workspaceID, now}
}

// Create validates and stores a task.
func (s *Service) Create(ctx context.Context, d task.Draft) (task.Task, error) {
	t, err := task.New(s.workspaceID, d, s.now())
	if err != nil {
		return t, err
	}
	if t, err = s.repo.Create(ctx, t); err != nil {
		return t, fmt.Errorf("create task: %w", err)
	}
	return t, nil
}

// Get returns one task.
func (s *Service) Get(ctx context.Context, id string) (task.Task, error) { return s.repo.Get(ctx, id) }

// List returns every task in manual order.
func (s *Service) List(ctx context.Context) ([]task.Task, error) {
	return s.repo.List(ctx, s.workspaceID)
}

// Edit applies change to a stored task and validates the result.
func (s *Service) Edit(ctx context.Context, id string, change func(*task.Task)) (task.Task, error) {
	t, err := s.repo.Update(ctx, id, func(t *task.Task) error {
		change(t)
		t.UpdatedAt = s.now().UTC()
		return t.Validate()
	})
	if err != nil {
		return t, fmt.Errorf("edit task: %w", err)
	}
	return t, nil
}

// SetStatus changes several tasks at once: all of them, or none on error.
func (s *Service) SetStatus(ctx context.Context, status task.Status, ids ...string) error {
	if err := s.repo.SetStatus(ctx, ids, status, s.now()); err != nil {
		return fmt.Errorf("set task status: %w", err)
	}
	return nil
}

// Move shifts a task by delta places among its siblings.
func (s *Service) Move(ctx context.Context, id string, delta int) error {
	return s.repo.Move(ctx, id, delta)
}

// Delete removes a task and its subtasks.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	return nil
}
