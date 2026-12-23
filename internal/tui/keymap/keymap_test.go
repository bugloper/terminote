package keymap

import (
	"testing"

	"charm.land/bubbles/v2/key"
)

// Keys that are active at the same time must not compete.
func TestNoConflicts(t *testing.T) {
	t.Parallel()
	list := []key.Binding{
		Up, Down, Top, Bottom, PageUp, PageDown, Left, Right, NextPanel, PrevPanel, Open, Back, Palette, Search, Refresh,
		ToggleSidebar, ToggleDetails, ToggleTheme, Help, Quit, ForceQuit, New, NewTask, NewNote, NewProject, NewSection,
		NewMilestone, Daily, Edit, Delete, Archive, Toggle, Subtask, Status, Priority, Mark, MoveDown, MoveUp, View, Sort, Filter,
		PrevMonth, NextMonth,
	}
	seen := map[string]string{}
	for _, b := range list {
		for _, k := range b.Keys() {
			if other, ok := seen[k]; ok {
				t.Errorf("%q means both %q and %q", k, other, b.Help().Desc)
			}
			seen[k] = b.Help().Desc
		}
	}
	for _, b := range []key.Binding{Save, Mode, FollowLink, Find, Replace} {
		for _, k := range b.Keys() {
			if other, ok := seen[k]; ok {
				t.Errorf("%q means both %q and, in a note, %q", k, other, b.Help().Desc)
			}
		}
	}
}
