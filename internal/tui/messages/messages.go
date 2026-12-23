// Package messages defines results that asynchronous commands send to the TUI.
package messages

import (
	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/tui/screens"
)

// Loaded carries a workspace snapshot. Seq identifies the request so that a
// slow, outdated response cannot replace newer data.
type Loaded struct {
	Seq  int
	Data *library.Snapshot
	Err  error
}

// Done reports a finished action.
type Done struct {
	Notice string
	GoTo   *screens.Route // where to go afterwards, if anywhere
	Select *screens.Route // row to select on the current screen
	Form   bool           // the action came from the open form
	Err    error
}

// NoteOpened carries a note's content.
type NoteOpened struct {
	Note note.Note
	Err  error
}

// NoteSaved reports a save of the note with the given id.
type NoteSaved struct {
	ID      string
	Version int // of the editor when the save began
	Saved   notes.Saved
	Err     error
}

// SaveDue fires when typing may have paused.
type SaveDue struct {
	ID      string
	Version int // -1 retries after a failure
}

// PreviewKey identifies one rendering of a note.
type PreviewKey struct {
	ID             string
	Version, Width int
	Dark           bool
}

// PreviewReady carries rendered Markdown.
type PreviewReady struct {
	Key   PreviewKey
	Lines []string
	Err   error
}

// SearchDone carries search results; Seq works as in Loaded.
type SearchDone struct {
	Seq  int
	Hits []search.Hit
	Err  error
}

// Recents carries recently used searches or commands.
type Recents struct {
	Kind   string
	Values []string
}

// ConfigSaved carries changed settings.
type ConfigSaved struct {
	Config config.Config
	Err    error
}
