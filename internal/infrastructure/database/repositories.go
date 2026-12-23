package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// timeLayout has a fixed width, so stored instants sort correctly as text.
const timeLayout = "2006-01-02T15:04:05.000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("stored timestamp: %w", err)
	}
	return t, nil
}

// WorkspaceRepository implements workspace.Repository.
type WorkspaceRepository struct{ q *sqlcgen.Queries }

// NewWorkspaceRepository returns a repository backed by db.
func NewWorkspaceRepository(db *sql.DB) *WorkspaceRepository {
	return &WorkspaceRepository{sqlcgen.New(db)}
}

var _ workspace.Repository = (*WorkspaceRepository)(nil)

func (r *WorkspaceRepository) CreateFirst(ctx context.Context, w workspace.Workspace) error {
	return r.q.CreateFirstWorkspace(ctx, sqlcgen.CreateFirstWorkspaceParams{
		ID: w.ID, Name: w.Name, CreatedAt: formatTime(w.CreatedAt), UpdatedAt: formatTime(w.UpdatedAt),
	})
}

func (r *WorkspaceRepository) First(ctx context.Context) (workspace.Workspace, error) {
	row, err := r.q.GetFirstWorkspace(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.Workspace{}, fmt.Errorf("workspace: %w", domain.ErrNotFound)
	}
	if err != nil {
		return workspace.Workspace{}, fmt.Errorf("read workspace: %w", err)
	}
	w := workspace.Workspace{ID: row.ID, Name: row.Name}
	if w.CreatedAt, err = parseTime(row.CreatedAt); err != nil {
		return workspace.Workspace{}, err
	}
	if w.UpdatedAt, err = parseTime(row.UpdatedAt); err != nil {
		return workspace.Workspace{}, err
	}
	return w, nil
}

// ProjectRepository implements project.Repository.
type ProjectRepository struct{ q *sqlcgen.Queries }

// NewProjectRepository returns a repository backed by db.
func NewProjectRepository(db *sql.DB) *ProjectRepository {
	return &ProjectRepository{sqlcgen.New(db)}
}

var _ project.Repository = (*ProjectRepository)(nil)

func (r *ProjectRepository) Create(ctx context.Context, p project.Project) error {
	params := sqlcgen.CreateProjectParams{
		ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Slug: p.Slug,
		Description: p.Description, Color: p.Color, Status: string(p.Status),
		Priority: int64(p.Priority), StartDate: nullDate(p.StartDate), DueDate: nullDate(p.DueDate),
		CreatedAt: formatTime(p.CreatedAt), UpdatedAt: formatTime(p.UpdatedAt),
	}
	if p.ArchivedAt != nil {
		params.ArchivedAt = sql.NullString{String: formatTime(*p.ArchivedAt), Valid: true}
	}
	err := r.q.CreateProject(ctx, params)
	// A clash on the primary key has its own code, so UNIQUE here means the slug.
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return project.ErrSlugTaken
	}
	return err
}

func (r *ProjectRepository) List(ctx context.Context, workspaceID string) ([]project.Project, error) {
	rows, err := r.q.ListProjects(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]project.Project, 0, len(rows))
	for _, row := range rows {
		p, err := toProject(row)
		if err != nil {
			return nil, fmt.Errorf("project %s: %w", row.ID, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func toProject(row sqlcgen.Project) (project.Project, error) {
	p := project.Project{
		ID: row.ID, WorkspaceID: row.WorkspaceID, Name: row.Name, Slug: row.Slug,
		Description: row.Description, Color: row.Color, Status: project.Status(row.Status),
		Priority: domain.Priority(row.Priority),
	}
	var err error
	if p.CreatedAt, err = parseTime(row.CreatedAt); err != nil {
		return p, err
	}
	if p.UpdatedAt, err = parseTime(row.UpdatedAt); err != nil {
		return p, err
	}
	if row.ArchivedAt.Valid {
		t, err := parseTime(row.ArchivedAt.String)
		if err != nil {
			return p, err
		}
		p.ArchivedAt = &t
	}
	if p.StartDate, err = parseNullDate(row.StartDate); err != nil {
		return p, err
	}
	p.DueDate, err = parseNullDate(row.DueDate)
	return p, err
}

func nullDate(d *domain.Date) sql.NullString {
	if d == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: d.String(), Valid: true}
}

func parseNullDate(s sql.NullString) (*domain.Date, error) {
	if !s.Valid {
		return nil, nil
	}
	d, err := domain.ParseDate(s.String)
	if err != nil {
		return nil, err
	}
	return &d, nil
}
