// Package workspaces coordinates workspace use cases.
package workspaces

import (
	"context"
	"fmt"
	"time"

	"github.com/bugloper/terminote/internal/domain/workspace"
)

// Service exposes workspace operations.
type Service struct {
	repo workspace.Repository
	now  func() time.Time
}

// New returns a Service. now supplies the current time.
func New(repo workspace.Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// EnsureDefault returns the user's workspace, creating it on first run. It is
// safe to call from several processes at once.
func (s *Service) EnsureDefault(ctx context.Context) (workspace.Workspace, error) {
	w, err := workspace.New(workspace.DefaultName, s.now())
	if err != nil {
		return workspace.Workspace{}, err
	}
	if err := s.repo.CreateFirst(ctx, w); err != nil {
		return workspace.Workspace{}, fmt.Errorf("initialise workspace: %w", err)
	}
	return s.repo.First(ctx)
}
