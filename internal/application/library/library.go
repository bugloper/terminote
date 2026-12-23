// Package library loads the workspace as one in-memory snapshot and answers
// questions about it. Note contents are left out and loaded when opened.
package library

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/milestone"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/tag"
	"github.com/bugloper/terminote/internal/domain/task"
)

// Repositories are the sources of a snapshot.
type Repositories struct {
	Projects   project.Repository
	Milestones milestone.Repository
	Tasks      task.Repository
	Notes      note.Repository
	Tags       tag.Repository
}

// Snapshot is the workspace at one moment. Treat it as read-only.
type Snapshot struct {
	Projects    []project.Project // by name
	Sections    []project.Section // by position
	Milestones  []milestone.Milestone
	Tasks       []task.Task // in manual order
	Notes       []note.Note // latest change first, without content
	Tags        []tag.Tag
	Links       []note.Link
	Attachments []note.Attachment

	projects map[string]int
	tasks    map[string]int
	notes    map[string]int
}

// Service loads snapshots.
type Service struct {
	repos       Repositories
	workspaceID string
}

// New returns a Service.
func New(repos Repositories, workspaceID string) *Service { return &Service{repos, workspaceID} }

// Load reads everything.
func (s *Service) Load(ctx context.Context) (*Snapshot, error) {
	var sn Snapshot
	var err error
	if sn.Projects, err = s.repos.Projects.List(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Sections, err = s.repos.Projects.ListSections(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Milestones, err = s.repos.Milestones.List(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Tasks, err = s.repos.Tasks.List(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Notes, err = s.repos.Notes.List(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Tags, err = s.repos.Tags.List(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Links, err = s.repos.Notes.Links(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	if sn.Attachments, err = s.repos.Notes.Attachments(ctx, s.workspaceID); err != nil {
		return nil, err
	}
	sn.projects = index(sn.Projects, func(p project.Project) string { return p.ID })
	sn.tasks = index(sn.Tasks, func(t task.Task) string { return t.ID })
	sn.notes = index(sn.Notes, func(n note.Note) string { return n.ID })
	return &sn, nil
}

func index[T any](items []T, id func(T) string) map[string]int {
	m := make(map[string]int, len(items))
	for i, it := range items {
		m[id(it)] = i
	}
	return m
}

// Project finds a project by id.
func (s *Snapshot) Project(id string) (p project.Project, ok bool) {
	i, ok := s.projects[id]
	if ok {
		p = s.Projects[i]
	}
	return p, ok
}

// Task finds a task by id.
func (s *Snapshot) Task(id string) (t task.Task, ok bool) {
	i, ok := s.tasks[id]
	if ok {
		t = s.Tasks[i]
	}
	return t, ok
}

// Note finds a note by id.
func (s *Snapshot) Note(id string) (n note.Note, ok bool) {
	i, ok := s.notes[id]
	if ok {
		n = s.Notes[i]
	}
	return n, ok
}

// NoteByTitle finds the note a [[link]] points to: the oldest with the title.
func (s *Snapshot) NoteByTitle(title string) (found note.Note, ok bool) {
	for _, n := range s.Notes {
		if strings.EqualFold(n.Title, title) && (!ok || n.ID < found.ID) {
			found, ok = n, true
		}
	}
	return found, ok
}

// LiveProjects returns the projects that are not archived.
func (s *Snapshot) LiveProjects() []project.Project {
	return where(s.Projects, func(p project.Project) bool { return p.Status != project.Archived })
}

// LiveNotes returns the notes that are not archived.
func (s *Snapshot) LiveNotes() []note.Note {
	return where(s.Notes, func(n note.Note) bool { return n.ArchivedAt == nil })
}

// LiveTasks returns the tasks that are not in an archived project.
func (s *Snapshot) LiveTasks() []task.Task {
	return where(s.Tasks, func(t task.Task) bool {
		p, ok := s.Project(t.ProjectID)
		return !ok || p.Status != project.Archived
	})
}

// ProjectTasks returns a project's tasks in manual order.
func (s *Snapshot) ProjectTasks(id string) []task.Task {
	return where(s.Tasks, func(t task.Task) bool { return t.ProjectID == id })
}

// ProjectSections returns a project's sections in order.
func (s *Snapshot) ProjectSections(id string) []project.Section {
	return where(s.Sections, func(x project.Section) bool { return x.ProjectID == id })
}

// ProjectMilestones returns a project's milestones by due date.
func (s *Snapshot) ProjectMilestones(id string) []milestone.Milestone {
	return where(s.Milestones, func(m milestone.Milestone) bool { return m.ProjectID == id })
}

// ProjectNotes returns a project's live notes.
func (s *Snapshot) ProjectNotes(id string) []note.Note {
	return where(s.LiveNotes(), func(n note.Note) bool { return n.ProjectID == id })
}

// NoteAttachments returns a note's attachments.
func (s *Snapshot) NoteAttachments(id string) []note.Attachment {
	return where(s.Attachments, func(a note.Attachment) bool { return a.NoteID == id })
}

// FilterTasks applies a view and a filter to the live tasks. Searching for a
// status looks beyond the view's own choice of open or completed tasks.
func (s *Snapshot) FilterTasks(v task.View, f task.Filter, today domain.Date) []task.Task {
	return where(s.LiveTasks(), func(t task.Task) bool {
		p, _ := s.Project(t.ProjectID)
		if f.Status != "" && (v == task.ViewAll || v == task.ViewByProject || v == task.ViewByPriority) {
			return f.Match(t, p.Slug)
		}
		return v.Match(t, today) && f.Match(t, p.Slug)
	})
}

// Backlinks returns the notes that link to id.
func (s *Snapshot) Backlinks(id string) []note.Note {
	var out []note.Note
	for _, l := range s.Links {
		if n, ok := s.Note(l.SourceID); ok && l.TargetID == id && l.SourceID != id {
			out = append(out, n)
		}
	}
	return out
}

// Outgoing returns the links in note id, resolved or not.
func (s *Snapshot) Outgoing(id string) []note.Link {
	return where(s.Links, func(l note.Link) bool { return l.SourceID == id })
}

// Related suggests up to limit other notes, scored by direct links, shared
// tags and a shared project.
func (s *Snapshot) Related(id string, limit int) []note.Note {
	self, ok := s.Note(id)
	if !ok {
		return nil
	}
	score := map[string]int{}
	for _, l := range s.Links {
		if l.SourceID == id && l.TargetID != "" {
			score[l.TargetID] += 3
		} else if l.TargetID == id {
			score[l.SourceID] += 3
		}
	}
	out := where(s.LiveNotes(), func(n note.Note) bool {
		for _, t := range n.Tags {
			if tag.Has(self.Tags, t) {
				score[n.ID] += 2
			}
		}
		if self.ProjectID != "" && n.ProjectID == self.ProjectID {
			score[n.ID]++
		}
		return n.ID != id && score[n.ID] > 0
	})
	slices.SortStableFunc(out, func(a, b note.Note) int { return cmp.Compare(score[b.ID], score[a.ID]) })
	return out[:min(limit, len(out))]
}

// TagUse counts the notes and tasks carrying a tag.
func (s *Snapshot) TagUse(name string) (notes, tasks int) {
	return len(s.TaggedNotes(name)), len(s.TaggedTasks(name))
}

// TaggedNotes returns the live notes carrying a tag.
func (s *Snapshot) TaggedNotes(name string) []note.Note {
	return where(s.LiveNotes(), func(n note.Note) bool { return tag.Has(n.Tags, name) })
}

// TaggedTasks returns the live tasks carrying a tag.
func (s *Snapshot) TaggedTasks(name string) []task.Task {
	return where(s.LiveTasks(), func(t task.Task) bool { return tag.Has(t.Tags, name) })
}

func where[T any](items []T, keep func(T) bool) []T {
	var out []T
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}
