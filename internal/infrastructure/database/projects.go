package database

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/milestone"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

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
	return convertOne(row, err, func(r *reader, w sqlcgen.Workspace) workspace.Workspace {
		return workspace.Workspace{ID: w.ID, Name: w.Name, CreatedAt: r.time(w.CreatedAt), UpdatedAt: r.time(w.UpdatedAt)}
	})
}

// ProjectRepository implements project.Repository.
type ProjectRepository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewProjectRepository returns a repository backed by db.
func NewProjectRepository(db *sql.DB) *ProjectRepository {
	return &ProjectRepository{db, sqlcgen.New(db)}
}

var _ project.Repository = (*ProjectRepository)(nil)

func toProject(r *reader, p sqlcgen.Project) project.Project {
	return project.Project{
		ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Slug: p.Slug, Description: p.Description,
		Color: p.Color, Status: project.Status(p.Status), Priority: domain.Priority(p.Priority),
		StartDate: r.optDate(p.StartDate), DueDate: r.optDate(p.DueDate),
		CreatedAt: r.time(p.CreatedAt), UpdatedAt: r.time(p.UpdatedAt), ArchivedAt: r.optTime(p.ArchivedAt),
	}
}

func (r *ProjectRepository) Create(ctx context.Context, p project.Project) error {
	err := r.q.CreateProject(ctx, sqlcgen.CreateProjectParams{
		ID: p.ID, WorkspaceID: p.WorkspaceID, Name: p.Name, Slug: p.Slug, Description: p.Description,
		Color: p.Color, Status: string(p.Status), Priority: int64(p.Priority),
		StartDate: formatOptDate(p.StartDate), DueDate: formatOptDate(p.DueDate),
		CreatedAt: formatTime(p.CreatedAt), UpdatedAt: formatTime(p.UpdatedAt), ArchivedAt: formatOptTime(p.ArchivedAt),
	})
	// A clash on the primary key has its own code, so UNIQUE here means the slug.
	if isUnique(err) {
		return project.ErrSlugTaken
	}
	return err
}

func (r *ProjectRepository) List(ctx context.Context, workspaceID string) ([]project.Project, error) {
	rows, err := r.q.ListProjects(ctx, workspaceID)
	return convertAll(rows, err, toProject)
}

func (r *ProjectRepository) Update(ctx context.Context, id string, change func(*project.Project) error) (p project.Project, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, err := q.GetProject(ctx, id)
		if p, err = convertOne(row, err, toProject); err != nil {
			return err
		}
		if err := change(&p); err != nil {
			return err
		}
		return q.UpdateProject(ctx, sqlcgen.UpdateProjectParams{
			Name: p.Name, Slug: p.Slug, Description: p.Description, Color: p.Color, Status: string(p.Status),
			Priority: int64(p.Priority), StartDate: formatOptDate(p.StartDate), DueDate: formatOptDate(p.DueDate),
			UpdatedAt: formatTime(p.UpdatedAt), ArchivedAt: formatOptTime(p.ArchivedAt), ID: id,
		})
	})
	return p, err
}

func toSection(r *reader, s sqlcgen.Section) project.Section {
	return project.Section{ID: s.ID, ProjectID: s.ProjectID, Name: s.Name, Position: int(s.Position),
		CreatedAt: r.time(s.CreatedAt), UpdatedAt: r.time(s.UpdatedAt)}
}

func (r *ProjectRepository) CreateSection(ctx context.Context, s project.Section) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		siblings, err := q.ListProjectSections(ctx, s.ProjectID)
		if err != nil {
			return err
		}
		position := int64(1)
		if n := len(siblings); n > 0 {
			position = siblings[n-1].Position + 1
		}
		return q.CreateSection(ctx, sqlcgen.CreateSectionParams{ID: s.ID, ProjectID: s.ProjectID, Name: s.Name,
			Position: position, CreatedAt: formatTime(s.CreatedAt), UpdatedAt: formatTime(s.UpdatedAt)})
	})
}

func (r *ProjectRepository) ListSections(ctx context.Context, workspaceID string) ([]project.Section, error) {
	rows, err := r.q.ListSections(ctx, workspaceID)
	return convertAll(rows, err, toSection)
}

func (r *ProjectRepository) RenameSection(ctx context.Context, id, name string, now time.Time) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		s, err := q.GetSection(ctx, id)
		if err != nil {
			return notFound(err)
		}
		return q.UpdateSection(ctx, sqlcgen.UpdateSectionParams{Name: name, Position: s.Position, UpdatedAt: formatTime(now), ID: id})
	})
}

func (r *ProjectRepository) MoveSection(ctx context.Context, id string, delta int) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		s, err := q.GetSection(ctx, id)
		if err != nil {
			return notFound(err)
		}
		all, err := q.ListProjectSections(ctx, s.ProjectID)
		if err != nil {
			return err
		}
		shift(all, func(o sqlcgen.Section) bool { return o.ID == id }, delta)
		for i, o := range all {
			if err := q.UpdateSection(ctx, sqlcgen.UpdateSectionParams{Name: o.Name, Position: int64(i + 1), UpdatedAt: o.UpdatedAt, ID: o.ID}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *ProjectRepository) DeleteSection(ctx context.Context, id string) error {
	return deleted(r.q.DeleteSection(ctx, id))
}

// shift moves the matching element by delta places, stopping at the ends.
func shift[T any](s []T, match func(T) bool, delta int) {
	i := slices.IndexFunc(s, match)
	step := 1
	if delta < 0 {
		step, delta = -1, -delta
	}
	for ; i >= 0 && delta > 0 && i+step >= 0 && i+step < len(s); delta-- {
		s[i], s[i+step] = s[i+step], s[i]
		i += step
	}
}

// MilestoneRepository implements milestone.Repository.
type MilestoneRepository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewMilestoneRepository returns a repository backed by db.
func NewMilestoneRepository(db *sql.DB) *MilestoneRepository {
	return &MilestoneRepository{db, sqlcgen.New(db)}
}

var _ milestone.Repository = (*MilestoneRepository)(nil)

func toMilestone(r *reader, m sqlcgen.Milestone) milestone.Milestone {
	return milestone.Milestone{ID: m.ID, ProjectID: m.ProjectID, Name: m.Name, Description: m.Description,
		DueDate: r.optDate(m.DueDate), Position: int(m.Position), CompletedAt: r.optTime(m.CompletedAt),
		CreatedAt: r.time(m.CreatedAt), UpdatedAt: r.time(m.UpdatedAt)}
}

func (r *MilestoneRepository) Create(ctx context.Context, m milestone.Milestone) error {
	return r.q.CreateMilestone(ctx, sqlcgen.CreateMilestoneParams{ID: m.ID, ProjectID: m.ProjectID, Name: m.Name,
		Description: m.Description, DueDate: formatOptDate(m.DueDate), Position: int64(m.Position),
		CompletedAt: formatOptTime(m.CompletedAt), CreatedAt: formatTime(m.CreatedAt), UpdatedAt: formatTime(m.UpdatedAt)})
}

func (r *MilestoneRepository) List(ctx context.Context, workspaceID string) ([]milestone.Milestone, error) {
	rows, err := r.q.ListMilestones(ctx, workspaceID)
	return convertAll(rows, err, toMilestone)
}

func (r *MilestoneRepository) Update(ctx context.Context, id string, change func(*milestone.Milestone) error) (m milestone.Milestone, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		row, err := q.GetMilestone(ctx, id)
		if m, err = convertOne(row, err, toMilestone); err != nil {
			return err
		}
		if err := change(&m); err != nil {
			return err
		}
		return q.UpdateMilestone(ctx, sqlcgen.UpdateMilestoneParams{Name: m.Name, Description: m.Description,
			DueDate: formatOptDate(m.DueDate), CompletedAt: formatOptTime(m.CompletedAt), UpdatedAt: formatTime(m.UpdatedAt), ID: id})
	})
	return m, err
}

func (r *MilestoneRepository) Delete(ctx context.Context, id string) error {
	return deleted(r.q.DeleteMilestone(ctx, id))
}
