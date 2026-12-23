// Package dashboard summarises a workspace for the overview screen.
package dashboard

import (
	"slices"
	"time"

	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
)

// Days is the length of the completion history.
const Days = 14

// ProjectProgress is a project with its share of finished tasks.
type ProjectProgress struct {
	Project     project.Project
	Done, Total int
}

// Summary is everything the dashboard shows.
type Summary struct {
	Projects  []ProjectProgress // active first, then planning and on hold
	Overdue   []task.Task
	Today     []task.Task // due or starting today, without the overdue ones
	Upcoming  []task.Task // the next seven days
	Completed []task.Task // latest first
	Notes     []note.Note // latest change first
	Open      int
	// History counts completed tasks per day; the last entry is today.
	History [Days]int
}

// Summarise computes the dashboard for a day, in the user's time zone.
func Summarise(sn *library.Snapshot, today domain.Date, loc *time.Location) Summary {
	var s Summary
	done, total := map[string]int{}, map[string]int{}
	weekEnd := today.AddDays(7)
	for _, t := range sn.LiveTasks() {
		if t.Status != task.Cancelled {
			total[t.ProjectID]++
		}
		if t.Open() {
			s.Open++
		}
		switch {
		case t.Status == task.Done:
			done[t.ProjectID]++
			s.Completed = append(s.Completed, t)
			if ago := domain.DateOf(t.CompletedAt.In(loc)).DaysUntil(today); ago >= 0 && ago < Days {
				s.History[Days-1-ago]++
			}
		case t.Overdue(today):
			s.Overdue = append(s.Overdue, t)
		case task.ViewToday.Match(t, today):
			s.Today = append(s.Today, t)
		case task.ViewUpcoming.Match(t, today) && t.DueDate.Compare(weekEnd) <= 0:
			s.Upcoming = append(s.Upcoming, t)
		}
	}
	for _, list := range [][]task.Task{s.Overdue, s.Today, s.Upcoming} {
		task.SortDue.Apply(list)
	}
	slices.SortStableFunc(s.Completed, func(a, b task.Task) int { return b.CompletedAt.Compare(*a.CompletedAt) })
	for _, status := range []project.Status{project.Active, project.Planning, project.OnHold} {
		for _, p := range sn.LiveProjects() {
			if p.Status == status {
				s.Projects = append(s.Projects, ProjectProgress{p, done[p.ID], total[p.ID]})
			}
		}
	}
	s.Notes = sn.LiveNotes()
	return s
}
