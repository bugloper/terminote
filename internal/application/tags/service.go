// Package tags coordinates tag use cases.
package tags

import (
	"context"
	"errors"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
)

// Service exposes tag operations.
type Service struct {
	repo        tag.Repository
	workspaceID string
}

// New returns a Service.
func New(repo tag.Repository, workspaceID string) *Service { return &Service{repo, workspaceID} }

// List returns every tag by name.
func (s *Service) List(ctx context.Context) ([]tag.Tag, error) {
	return s.repo.List(ctx, s.workspaceID)
}

// Rename changes a tag everywhere it is used.
func (s *Service) Rename(ctx context.Context, id, name string) error {
	name, err := tag.Clean(name)
	if err != nil {
		return err
	}
	err = s.repo.Rename(ctx, id, name)
	if errors.Is(err, domain.ErrConflict) {
		return &domain.ValidationError{Field: "tag", Message: "already exists"}
	}
	return err
}

// Delete removes a tag from everything that uses it.
func (s *Service) Delete(ctx context.Context, id string) error { return s.repo.Delete(ctx, id) }
