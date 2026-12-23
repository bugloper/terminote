// Package workspace models the container that owns all of a user's data.
package workspace

import (
	"context"
	"time"

	"github.com/bugloper/terminote/internal/domain"
)

// DefaultName is given to the workspace created on first run.
const DefaultName = "Personal"

// Workspace is the root of the data model.
type Workspace struct {
	ID        string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// New builds a valid workspace.
func New(name string, now time.Time) (Workspace, error) {
	name, err := domain.CleanLine("name", name, 120)
	if err != nil {
		return Workspace{}, err
	}
	id, err := domain.NewID()
	if err != nil {
		return Workspace{}, err
	}
	now = now.UTC()
	return Workspace{ID: id, Name: name, CreatedAt: now, UpdatedAt: now}, nil
}

// Repository persists workspaces.
type Repository interface {
	// CreateFirst atomically stores w only if no workspace exists yet.
	CreateFirst(ctx context.Context, w Workspace) error
	// First returns the oldest workspace, or domain.ErrNotFound.
	First(ctx context.Context) (Workspace, error)
}
