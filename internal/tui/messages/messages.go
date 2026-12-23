// Package messages defines results that asynchronous commands send to the TUI.
package messages

import "github.com/bugloper/terminote/internal/domain/project"

// ProjectsLoaded carries a finished load. Seq identifies the request so that a
// slow, outdated response cannot replace newer data.
type ProjectsLoaded struct {
	Seq      int
	Projects []project.Project
	Err      error
}

// ProjectCreated carries the outcome of a create request.
type ProjectCreated struct {
	Project project.Project
	Err     error
}
