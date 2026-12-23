// Package keymap is the single source of keyboard bindings and their help.
package keymap

import "charm.land/bubbles/v2/key"

// Global bindings, active whenever no dialog is open.
var (
	Up            = bind("j/k", "move", "k", "up")
	Down          = bind("j/k", "move", "j", "down")
	Top           = bind("g/G", "first / last", "g", "home")
	Bottom        = bind("g/G", "first / last", "G", "end")
	Left          = bind("h/l", "previous / next panel", "h", "left")
	Right         = bind("h/l", "previous / next panel", "l", "right")
	NextPanel     = bind("tab", "next panel", "tab")
	PrevPanel     = bind("shift+tab", "previous panel", "shift+tab")
	Open          = bind("enter", "open", "enter")
	Back          = bind("esc", "go back", "esc")
	New           = bind("n", "new project", "n")
	Refresh       = bind("r", "reload data", "r")
	ToggleSidebar = bind("[", "toggle sidebar", "[")
	ToggleDetails = bind("]", "toggle details", "]")
	ToggleTheme   = bind("t", "dark / light theme", "t")
	Help          = bind("?", "help", "?")
	Quit          = bind("q", "quit", "q")
	ForceQuit     = bind("ctrl+c", "quit from anywhere", "ctrl+c")
)

// Dialog bindings.
var (
	Submit    = bind("enter", "create", "enter")
	Cancel    = bind("esc", "cancel", "esc")
	NextField = bind("tab", "next field", "tab", "down")
	PrevField = bind("shift+tab", "previous field", "shift+tab", "up")
)

// Group is a titled set of bindings on the help screen.
type Group struct {
	Title    string
	Bindings []key.Binding
}

// HelpGroups lists every global binding once.
func HelpGroups() []Group {
	return []Group{
		{"Navigate", []key.Binding{Down, Top, Open, Back}},
		{"Panels", []key.Binding{NextPanel, PrevPanel, Right, ToggleSidebar, ToggleDetails}},
		{"Actions", []key.Binding{New, Refresh, ToggleTheme, Help, Quit, ForceQuit}},
	}
}

func bind(label, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(label, desc))
}
