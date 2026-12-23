// Package task models tasks, subtasks and the views over them.
package task

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
)

// Status is where a task stands.
type Status string

const (
	Todo       Status = "todo"
	InProgress Status = "in_progress"
	Done       Status = "done"
	Cancelled  Status = "cancelled"
)

// Statuses lists every status in order.
var Statuses = []Status{Todo, InProgress, Done, Cancelled}

// Label is the human-readable form.
func (s Status) Label() string {
	switch s {
	case Todo:
		return "Todo"
	case InProgress:
		return "In Progress"
	case Done:
		return "Done"
	case Cancelled:
		return "Cancelled"
	default:
		return string(s)
	}
}

// ParseStatus reads a status name in either its stored or displayed form.
func ParseStatus(s string) (Status, error) {
	for _, st := range Statuses {
		if strings.EqualFold(s, string(st)) || strings.EqualFold(s, st.Label()) {
			return st, nil
		}
	}
	return "", &domain.ValidationError{Field: "status", Message: "must be todo, in_progress, done or cancelled"}
}

// Task is a unit of work. Empty reference ids mean "none".
type Task struct {
	ID          string
	WorkspaceID string
	ProjectID   string
	SectionID   string
	MilestoneID string
	ParentID    string
	Title       string
	Description string
	Status      Status
	Priority    domain.Priority
	StartDate   *domain.Date
	DueDate     *domain.Date
	Position    int
	Tags        []string
	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Draft holds the user-editable fields of a new task.
type Draft struct {
	Title, Description             string
	ProjectID, SectionID, ParentID string
	MilestoneID                    string
	Status                         Status // empty means Todo
	Priority                       domain.Priority
	StartDate, DueDate             *domain.Date
	Tags                           []string
}

// New builds a valid task. The repository assigns its position.
func New(workspaceID string, d Draft, now time.Time) (Task, error) {
	id, err := domain.NewID()
	if err != nil {
		return Task{}, err
	}
	now = now.UTC()
	t := Task{
		ID: id, WorkspaceID: workspaceID, ProjectID: d.ProjectID, SectionID: d.SectionID,
		MilestoneID: d.MilestoneID, ParentID: d.ParentID, Title: d.Title, Description: d.Description,
		Priority: d.Priority, StartDate: d.StartDate, DueDate: d.DueDate, Tags: d.Tags,
		CreatedAt: now, UpdatedAt: now,
	}
	if d.Status == "" {
		d.Status = Todo
	}
	t.SetStatus(d.Status, now)
	return t, t.Validate()
}

// Validate cleans the text fields and checks every rule.
func (t *Task) Validate() (err error) {
	if t.Title, err = domain.CleanLine("title", t.Title, 300); err != nil {
		return err
	}
	if t.Description, err = domain.CleanText("description", t.Description, 20000); err != nil {
		return err
	}
	if t.Tags, err = tag.CleanAll(t.Tags); err != nil {
		return err
	}
	if !slices.Contains(Statuses, t.Status) {
		return &domain.ValidationError{Field: "status", Message: "is not a task status"}
	}
	if t.ProjectID == "" && (t.SectionID != "" || t.MilestoneID != "") {
		return &domain.ValidationError{Field: "section", Message: "needs a project"}
	}
	return domain.CheckRange(t.StartDate, t.DueDate)
}

// SetStatus changes the status and keeps CompletedAt consistent with it.
func (t *Task) SetStatus(s Status, now time.Time) {
	if s == Done && t.CompletedAt == nil {
		now = now.UTC()
		t.CompletedAt = &now
	}
	if s != Done {
		t.CompletedAt = nil
	}
	t.Status = s
}

// Open reports whether work remains.
func (t Task) Open() bool { return t.Status == Todo || t.Status == InProgress }

// Overdue reports whether an open task's due date has passed.
func (t Task) Overdue(today domain.Date) bool {
	return t.Open() && t.DueDate != nil && t.DueDate.Compare(today) < 0
}

// Repository persists tasks together with their tags.
type Repository interface {
	Create(ctx context.Context, t Task) (Task, error)
	Get(ctx context.Context, id string) (Task, error)
	List(ctx context.Context, workspaceID string) ([]Task, error)
	// Update applies change in one transaction. Moving a task to another
	// project or section takes its subtasks along.
	Update(ctx context.Context, id string, change func(*Task) error) (Task, error)
	// SetStatus updates all ids or none.
	SetStatus(ctx context.Context, ids []string, s Status, now time.Time) error
	// Move shifts a task by delta places among its siblings.
	Move(ctx context.Context, id string, delta int) error
	// Delete removes a task and its subtasks.
	Delete(ctx context.Context, id string) error
}
