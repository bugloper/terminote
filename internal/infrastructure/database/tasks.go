package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// TaskRepository implements task.Repository.
type TaskRepository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewTaskRepository returns a repository backed by db.
func NewTaskRepository(db *sql.DB) *TaskRepository { return &TaskRepository{db, sqlcgen.New(db)} }

var _ task.Repository = (*TaskRepository)(nil)

func toTask(r *reader, t sqlcgen.Task) task.Task {
	return task.Task{
		ID: t.ID, WorkspaceID: t.WorkspaceID, ProjectID: deref(t.ProjectID), SectionID: deref(t.SectionID),
		MilestoneID: deref(t.MilestoneID), ParentID: deref(t.ParentID), Title: t.Title, Description: t.Description,
		Status: task.Status(t.Status), Priority: domain.Priority(t.Priority),
		StartDate: r.optDate(t.StartDate), DueDate: r.optDate(t.DueDate), Position: int(t.Position),
		CompletedAt: r.optTime(t.CompletedAt), CreatedAt: r.time(t.CreatedAt), UpdatedAt: r.time(t.UpdatedAt),
	}
}

func (r *TaskRepository) Create(ctx context.Context, t task.Task) (task.Task, error) {
	err := inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		if t.ParentID != "" {
			parent, err := q.GetTask(ctx, t.ParentID)
			if err != nil {
				return fmt.Errorf("parent task: %w", notFound(err))
			}
			// A subtask always lives where its parent does.
			t.ProjectID, t.SectionID = deref(parent.ProjectID), deref(parent.SectionID)
		}
		position, err := q.NextTaskPosition(ctx, t.WorkspaceID)
		if err != nil {
			return err
		}
		t.Position = int(position)
		if err := q.CreateTask(ctx, sqlcgen.CreateTaskParams{
			ID: t.ID, WorkspaceID: t.WorkspaceID, ProjectID: optID(t.ProjectID), SectionID: optID(t.SectionID),
			MilestoneID: optID(t.MilestoneID), ParentID: optID(t.ParentID), Title: t.Title, Description: t.Description,
			Status: string(t.Status), Priority: int64(t.Priority), StartDate: formatOptDate(t.StartDate),
			DueDate: formatOptDate(t.DueDate), Position: position, CompletedAt: formatOptTime(t.CompletedAt),
			CreatedAt: formatTime(t.CreatedAt), UpdatedAt: formatTime(t.UpdatedAt),
		}); err != nil {
			return err
		}
		return setTaskTags(ctx, q, t)
	})
	return t, err
}

func (r *TaskRepository) Get(ctx context.Context, id string) (t task.Task, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		t, err = getTask(ctx, q, id)
		return err
	})
	return t, err
}

func getTask(ctx context.Context, q *sqlcgen.Queries, id string) (task.Task, error) {
	row, err := q.GetTask(ctx, id)
	t, err := convertOne(row, err, toTask)
	if err != nil {
		return t, err
	}
	t.Tags, err = q.TagsOfTask(ctx, id)
	return t, err
}

func (r *TaskRepository) List(ctx context.Context, workspaceID string) (out []task.Task, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		rows, err := q.ListTasks(ctx, workspaceID)
		if out, err = convertAll(rows, err, toTask); err != nil {
			return err
		}
		pairs, err := q.ListTaskTags(ctx, workspaceID)
		if err != nil {
			return err
		}
		tags := map[string][]string{}
		for _, p := range pairs {
			tags[p.TaskID] = append(tags[p.TaskID], p.Name)
		}
		for i := range out {
			out[i].Tags = tags[out[i].ID]
		}
		return nil
	})
	return out, err
}

func updateTask(ctx context.Context, q *sqlcgen.Queries, t task.Task) error {
	return q.UpdateTask(ctx, sqlcgen.UpdateTaskParams{
		ProjectID: optID(t.ProjectID), SectionID: optID(t.SectionID), MilestoneID: optID(t.MilestoneID),
		ParentID: optID(t.ParentID), Title: t.Title, Description: t.Description, Status: string(t.Status),
		Priority: int64(t.Priority), StartDate: formatOptDate(t.StartDate), DueDate: formatOptDate(t.DueDate),
		Position: int64(t.Position), CompletedAt: formatOptTime(t.CompletedAt), UpdatedAt: formatTime(t.UpdatedAt), ID: t.ID,
	})
}

func (r *TaskRepository) Update(ctx context.Context, id string, change func(*task.Task) error) (t task.Task, err error) {
	err = inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		if t, err = getTask(ctx, q, id); err != nil {
			return err
		}
		before := t
		if err := change(&t); err != nil {
			return err
		}
		if t.ProjectID != before.ProjectID {
			// References into the old project no longer apply unless replaced.
			if t.SectionID == before.SectionID {
				t.SectionID = ""
			}
			if t.MilestoneID == before.MilestoneID {
				t.MilestoneID = ""
			}
		}
		moved := t.ProjectID != before.ProjectID || t.SectionID != before.SectionID
		if moved && t.ParentID == before.ParentID {
			t.ParentID = "" // moved on its own, so it leaves its parent
		}
		if err := updateTask(ctx, q, t); err != nil {
			return err
		}
		if moved {
			if err := moveSubtasks(ctx, q, t); err != nil {
				return err
			}
		}
		return setTaskTags(ctx, q, t)
	})
	return t, err
}

// moveSubtasks brings all descendants of parent to its project and section.
func moveSubtasks(ctx context.Context, q *sqlcgen.Queries, parent task.Task) error {
	rows, err := q.ListSubtasks(ctx, &parent.ID)
	children, err := convertAll(rows, err, toTask)
	if err != nil {
		return err
	}
	for _, c := range children {
		if c.ProjectID != parent.ProjectID {
			c.MilestoneID = ""
		}
		c.ProjectID, c.SectionID, c.UpdatedAt = parent.ProjectID, parent.SectionID, parent.UpdatedAt
		if err := updateTask(ctx, q, c); err != nil {
			return err
		}
		if err := moveSubtasks(ctx, q, c); err != nil {
			return err
		}
	}
	return nil
}

func (r *TaskRepository) SetStatus(ctx context.Context, ids []string, s task.Status, now time.Time) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		for _, id := range ids {
			row, err := q.GetTask(ctx, id)
			t, err := convertOne(row, err, toTask)
			if err != nil {
				return err
			}
			t.SetStatus(s, now)
			t.UpdatedAt = now
			if err := updateTask(ctx, q, t); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *TaskRepository) Move(ctx context.Context, id string, delta int) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		t, err := q.GetTask(ctx, id)
		if err != nil {
			return notFound(err)
		}
		var rows []sqlcgen.Task
		if t.ParentID != nil {
			rows, err = q.ListSubtasks(ctx, t.ParentID)
		} else {
			rows, err = q.ListRootTasks(ctx, sqlcgen.ListRootTasksParams{ProjectID: t.ProjectID, SectionID: t.SectionID})
		}
		siblings, err := convertAll(rows, err, toTask)
		if err != nil {
			return err
		}
		// Deal the same positions out again in the new order, so that tasks
		// outside this group keep their places.
		positions := make([]int, len(siblings))
		for i, s := range siblings {
			positions[i] = s.Position
		}
		shift(siblings, func(o task.Task) bool { return o.ID == id }, delta)
		for i, s := range siblings {
			if s.Position == positions[i] {
				continue
			}
			s.Position = positions[i]
			if err := updateTask(ctx, q, s); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *TaskRepository) Delete(ctx context.Context, id string) error {
	return deleted(r.q.DeleteTask(ctx, id))
}

func setTaskTags(ctx context.Context, q *sqlcgen.Queries, t task.Task) error {
	if err := q.ClearTaskTags(ctx, t.ID); err != nil {
		return err
	}
	for _, name := range t.Tags {
		id, err := ensureTag(ctx, q, t.WorkspaceID, name, t.UpdatedAt)
		if err != nil {
			return err
		}
		if err := q.AddTaskTag(ctx, sqlcgen.AddTaskTagParams{TaskID: t.ID, TagID: id}); err != nil {
			return err
		}
	}
	return nil
}

func ensureTag(ctx context.Context, q *sqlcgen.Queries, workspaceID, name string, now time.Time) (string, error) {
	id, err := domain.NewID()
	if err != nil {
		return "", err
	}
	if err := q.CreateTag(ctx, sqlcgen.CreateTagParams{ID: id, WorkspaceID: workspaceID, Name: name, CreatedAt: formatTime(now)}); err != nil {
		return "", err
	}
	row, err := q.GetTagByName(ctx, sqlcgen.GetTagByNameParams{WorkspaceID: workspaceID, Name: name})
	return row.ID, err
}

// TagRepository implements tag.Repository.
type TagRepository struct{ q *sqlcgen.Queries }

// NewTagRepository returns a repository backed by db.
func NewTagRepository(db *sql.DB) *TagRepository { return &TagRepository{sqlcgen.New(db)} }

var _ tag.Repository = (*TagRepository)(nil)

func (r *TagRepository) List(ctx context.Context, workspaceID string) ([]tag.Tag, error) {
	rows, err := r.q.ListTags(ctx, workspaceID)
	return convertAll(rows, err, func(r *reader, t sqlcgen.Tag) tag.Tag {
		return tag.Tag{ID: t.ID, Name: t.Name, CreatedAt: r.time(t.CreatedAt)}
	})
}

func (r *TagRepository) Rename(ctx context.Context, id, name string) error {
	n, err := r.q.RenameTag(ctx, sqlcgen.RenameTagParams{Name: name, ID: id})
	if isUnique(err) {
		return domain.ErrConflict
	}
	return deleted(n, err)
}

func (r *TagRepository) Delete(ctx context.Context, id string) error {
	return deleted(r.q.DeleteTag(ctx, id))
}
