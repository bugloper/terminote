// Package keymap is the single source of keyboard bindings and their help.
package keymap

import "charm.land/bubbles/v2/key"

// Bindings active whenever no dialog is open and no note is being edited.
var (
	Up            = bind("j/k", "move", "k", "up")
	Down          = bind("j/k", "move", "j", "down")
	Top           = bind("g/G", "first / last", "g", "home")
	Bottom        = bind("g/G", "first / last", "G", "end")
	PageUp        = bind("pgup/pgdn", "page up / down", "pgup")
	PageDown      = bind("pgup/pgdn", "page up / down", "pgdown")
	Left          = bind("h/l", "previous / next panel", "h", "left")
	Right         = bind("h/l", "previous / next panel", "l", "right")
	NextPanel     = bind("tab", "next panel", "tab")
	PrevPanel     = bind("shift+tab", "previous panel", "shift+tab")
	Open          = bind("enter", "open", "enter")
	Back          = bind("esc", "back", "esc")
	Palette       = bind("ctrl+p", "commands", "ctrl+p")
	Search        = bind("/", "search", "/")
	Refresh       = bind("r", "reload data", "r")
	ToggleSidebar = bind("[", "toggle sidebar", "[")
	ToggleDetails = bind("]", "toggle details", "]")
	ToggleTheme   = bind("t", "dark / light theme", "t")
	Help          = bind("?", "help", "?")
	Quit          = bind("q", "quit", "q")
	ForceQuit     = bind("ctrl+c", "quit from anywhere", "ctrl+c")

	New          = bind("n", "new", "n")
	NewTask      = bind("T", "new task", "T")
	NewNote      = bind("N", "new note", "N")
	NewProject   = bind("P", "new project", "P")
	NewSection   = bind("S", "new section", "S")
	NewMilestone = bind("M", "new milestone", "M")
	Daily        = bind("D", "today's daily note", "D")
	Edit         = bind("e", "edit", "e")
	Delete       = bind("d", "delete", "d")
	Archive      = bind("A", "archive / restore", "A")

	Toggle   = bind("space", "complete", "space", "x")
	Subtask  = bind("a", "add subtask", "a")
	Status   = bind("s", "next status", "s")
	Priority = bind("p", "next priority", "p")
	Mark     = bind("m", "mark for bulk actions", "m")
	MoveDown = bind("J/K", "reorder", "J", "shift+down")
	MoveUp   = bind("J/K", "reorder", "K", "shift+up")
	View     = bind("v", "next task view", "v")
	Sort     = bind("o", "next sort order", "o")
	Filter   = bind("f", "filter list", "f")

	DayLeft   = bind("←/→", "previous / next day", "left")
	DayRight  = bind("←/→", "previous / next day", "right")
	PrevMonth = bind(",/.", "previous / next month", ",")
	NextMonth = bind(",/.", "previous / next month", ".")
)

// Note bindings. The control keys work both while editing and while reading.
var (
	Write      = bind("enter/i", "write", "enter", "i")
	StopWrite  = bind("esc", "stop writing", "esc")
	Save       = bind("ctrl+s", "save now", "ctrl+s")
	Mode       = bind("ctrl+e", "edit/preview/split", "ctrl+e")
	FollowLink = bind("ctrl+g", "follow [[link]]", "ctrl+g")
	Find       = bind("ctrl+f", "find", "ctrl+f")
	Replace    = bind("ctrl+r", "find and replace", "ctrl+r")

	Checkbox = bind("ctrl+t", "checkbox", "ctrl+t")

	// Handled inside the editor; listed here for the help screen.
	editorHelp = []key.Binding{
		bind("ctrl+z/y", "undo / redo", "ctrl+z"),
		bind("shift+arrows", "select", "shift+left"),
		bind("ctrl+c/x/v", "copy / cut / paste", "ctrl+x"),
		Checkbox,
		bind("ctrl+b", "bold", "ctrl+b"),
		bind("alt+i", "italic", "alt+i"),
		bind("[[", "link to a note", "[["),
	}
)

// Dialog bindings.
var (
	Submit     = bind("enter", "save", "enter")
	SubmitArea = bind("ctrl+s", "save", "ctrl+s")
	Cancel     = bind("esc", "cancel", "esc")
	NextField  = bind("tab", "next field", "tab")
	PrevField  = bind("shift+tab", "previous field", "shift+tab")
	Choose     = bind("←/→", "choose", "left", "right")
	Yes        = bind("y", "yes", "y", "Y")
	No         = bind("n", "no", "n", "N", "esc", "q")
)

// Group is a titled set of bindings on the help screen.
type Group struct {
	Title    string
	Bindings []key.Binding
}

// HelpGroups lists every binding once.
func HelpGroups() []Group {
	return []Group{
		{"Go", []key.Binding{Palette, Search, Down, Top, PageDown, Open, Back, Daily}},
		{"Create and change", []key.Binding{New, NewTask, NewNote, NewProject, NewSection, NewMilestone, Edit, Archive, Delete}},
		{"Tasks", []key.Binding{Toggle, Status, Priority, Subtask, Mark, MoveDown, View, Sort, Filter}},
		{"Notes", append([]key.Binding{Write, StopWrite, Save, Mode, FollowLink, Find, Replace}, editorHelp...)},
		{"Calendar", []key.Binding{DayLeft, PrevMonth}},
		{"Window", []key.Binding{NextPanel, PrevPanel, Right, ToggleSidebar, ToggleDetails, ToggleTheme, Refresh, Help, Quit, ForceQuit}},
	}
}

func bind(label, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(label, desc))
}
