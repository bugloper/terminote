package task

import (
	"cmp"
	"slices"
	"strings"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
)

// View is a named selection of tasks.
type View string

const (
	ViewAll        View = "all"
	ViewToday      View = "today"
	ViewUpcoming   View = "upcoming"
	ViewOverdue    View = "overdue"
	ViewCompleted  View = "completed"
	ViewByProject  View = "by project"
	ViewByPriority View = "by priority"
)

// Views lists every view in display order.
var Views = []View{ViewAll, ViewToday, ViewUpcoming, ViewOverdue, ViewCompleted, ViewByProject, ViewByPriority}

// Match reports whether t belongs to v on the given day. The grouped views and
// ViewAll contain every open task.
func (v View) Match(t Task, today domain.Date) bool {
	switch v {
	case ViewToday:
		return t.Open() && (t.DueDate != nil && t.DueDate.Compare(today) <= 0 || t.StartDate != nil && *t.StartDate == today)
	case ViewUpcoming:
		return t.Open() && t.DueDate != nil && t.DueDate.Compare(today) > 0
	case ViewOverdue:
		return t.Overdue(today)
	case ViewCompleted:
		return t.Status == Done
	default:
		return t.Open()
	}
}

// Sort is an ordering of tasks.
type Sort string

const (
	SortManual   Sort = "manual"
	SortDue      Sort = "due date"
	SortPriority Sort = "priority"
	SortTitle    Sort = "title"
	SortNewest   Sort = "newest"
)

// Sorts lists every ordering.
var Sorts = []Sort{SortManual, SortDue, SortPriority, SortTitle, SortNewest}

// Apply sorts ts in place. Ties keep their manual order.
func (s Sort) Apply(ts []Task) {
	slices.SortStableFunc(ts, func(a, b Task) int {
		switch s {
		case SortDue:
			return cmp.Or(domain.CompareOptional(a.DueDate, b.DueDate), cmp.Compare(b.Priority, a.Priority))
		case SortPriority:
			return cmp.Or(cmp.Compare(b.Priority, a.Priority), domain.CompareOptional(a.DueDate, b.DueDate))
		case SortTitle:
			return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case SortNewest:
			return strings.Compare(b.ID, a.ID) // ids are time-ordered
		default:
			return cmp.Compare(a.Position, b.Position)
		}
	})
}

// Filter narrows a list. Empty fields match everything.
type Filter struct {
	Words    []string
	Tags     []string
	Priority *domain.Priority
	Project  string // slug
	Status   Status
}

// ParseFilter reads words plus #tag, !priority, @project-slug and
// is:status terms. Words must all appear in the title or description.
func ParseFilter(s string) (Filter, error) {
	var f Filter
	for _, w := range strings.Fields(s) {
		switch rest := w[1:]; {
		case w[0] == '#' && rest != "":
			f.Tags = append(f.Tags, rest)
		case w[0] == '!' && rest != "":
			p, err := domain.ParsePriority(rest)
			if err != nil {
				return f, err
			}
			f.Priority = &p
		case w[0] == '@' && rest != "":
			f.Project = strings.ToLower(rest)
		case strings.HasPrefix(w, "is:"):
			st, err := ParseStatus(w[3:])
			if err != nil {
				return f, err
			}
			f.Status = st
		default:
			f.Words = append(f.Words, strings.ToLower(w))
		}
	}
	return f, nil
}

// Match reports whether t passes; projectSlug is the slug of t's project.
func (f Filter) Match(t Task, projectSlug string) bool {
	if f.Priority != nil && t.Priority != *f.Priority || f.Status != "" && t.Status != f.Status ||
		f.Project != "" && f.Project != projectSlug {
		return false
	}
	for _, name := range f.Tags {
		if !tag.Has(t.Tags, name) {
			return false
		}
	}
	if len(f.Words) == 0 {
		return true
	}
	text := strings.ToLower(t.Title + "\n" + t.Description)
	return !slices.ContainsFunc(f.Words, func(w string) bool { return !strings.Contains(text, w) })
}

// Node is a task placed in a tree.
type Node struct {
	Task  Task
	Depth int
	// Children and DoneChildren count direct subtasks, shown or not.
	Children, DoneChildren int
}

// Tree arranges the tasks in shown so that subtasks follow their parent. A
// subtask whose parent is not shown becomes a root. all supplies the counts.
func Tree(shown, all []Task) []Node {
	children, present := map[string][]Task{}, map[string]bool{}
	count, done := map[string]int{}, map[string]int{}
	for _, t := range all {
		count[t.ParentID]++
		if t.Status == Done {
			done[t.ParentID]++
		}
	}
	for _, t := range shown {
		present[t.ID] = true
	}
	var roots []Task
	for _, t := range shown {
		if t.ParentID != "" && present[t.ParentID] {
			children[t.ParentID] = append(children[t.ParentID], t)
		} else {
			roots = append(roots, t)
		}
	}
	out := make([]Node, 0, len(shown))
	var walk func([]Task, int)
	walk = func(ts []Task, depth int) {
		for _, t := range ts {
			out = append(out, Node{t, depth, count[t.ID], done[t.ID]})
			walk(children[t.ID], depth+1)
		}
	}
	walk(roots, 0)
	return out
}

// Progress counts finished work, ignoring cancelled tasks.
func Progress(ts []Task) (done, total int) {
	for _, t := range ts {
		if t.Status == Cancelled {
			continue
		}
		total++
		if t.Status == Done {
			done++
		}
	}
	return done, total
}
