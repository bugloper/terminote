// Package screens turns application data into the content of each screen.
package screens

import (
	"slices"

	"github.com/bugloper/terminote/internal/domain/project"
)

// Kind identifies a screen.
type Kind string

// The first five are also the accepted values of default_view.
const (
	Overview   Kind = "overview"
	Today      Kind = "today"
	Tasks      Kind = "tasks"
	Notes      Kind = "notes"
	Calendar   Kind = "calendar"
	Project    Kind = "project"
	NewProject Kind = "new-project" // an action in the sidebar, not a screen
	Tags       Kind = "tags"
	Daily      Kind = "daily"
	Archived   Kind = "archived"
)

// Route is a navigable place. ProjectID is set only for Project.
type Route struct {
	Kind      Kind
	ProjectID string
}

// planned describes a screen whose feature is not built yet. The screen says
// so plainly instead of imitating a working feature.
type planned struct{ summary, milestone string }

var plans = map[Kind]planned{
	Today:    {"Tasks due or started today, with anything overdue.", "M2 · Projects and tasks"},
	Tasks:    {"Every task, with sorting, filtering and one-key completion.", "M2 · Projects and tasks"},
	Archived: {"Archived projects, ready to be restored.", "M2 · Projects and tasks"},
	Notes:    {"Markdown notes with edit, preview and split modes.", "M3 · Notes and editor"},
	Tags:     {"Browse notes and tasks by tag.", "M4 · Productivity"},
	Daily:    {"One journal page per day, created from your template.", "M4 · Productivity"},
	Calendar: {"Due dates and daily notes by month.", "M4 · Productivity"},
}

type label struct{ icon, name string }

var labels = map[Kind]label{
	Overview:   {"◆", "Overview"},
	Today:      {"●", "Today"},
	Tasks:      {"✓", "All Tasks"},
	Notes:      {"≡", "All Notes"},
	Calendar:   {"▦", "Calendar"},
	NewProject: {"+", "New project"},
	Tags:       {"#", "Tags"},
	Daily:      {"◷", "Daily Notes"},
	Archived:   {"▣", "Archived"},
}

func findProject(ps []project.Project, id string) (project.Project, bool) {
	i := slices.IndexFunc(ps, func(p project.Project) bool { return p.ID == id })
	if i < 0 {
		return project.Project{}, false
	}
	return ps[i], true
}

func unarchived(ps []project.Project) []project.Project {
	var out []project.Project
	for _, p := range ps {
		if p.Status != project.Archived {
			out = append(out, p)
		}
	}
	return out
}
