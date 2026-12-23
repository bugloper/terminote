package app

import (
	"context"
	"database/sql"
	"fmt"
	"image/color"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bugloper/terminote/internal/application/projects"
	"github.com/bugloper/terminote/internal/application/workspaces"
	"github.com/bugloper/terminote/internal/infrastructure/database"
	"github.com/bugloper/terminote/internal/tui/messages"
	"github.com/bugloper/terminote/internal/tui/screens"
)

// harness drives the real model over a real database, running commands inline.
type harness struct {
	t    *testing.T
	m    *Model
	db   *sql.DB
	svc  *projects.Service
	quit bool
}

func start(t *testing.T, width, height int, names ...string) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	db, err := database.Open(t.Context(), path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w, err := workspaces.New(database.NewWorkspaceRepository(db), time.Now).EnsureDefault(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	svc := projects.New(database.NewProjectRepository(db), w.ID, time.Now)
	for _, n := range names {
		if _, err := svc.Create(t.Context(), n, "About "+n); err != nil {
			t.Fatal(err)
		}
	}
	h := &harness{t: t, db: db, svc: svc, m: New(context.Background(), Options{
		Projects: svc, Workspace: w, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		DatabasePath: path, Location: time.UTC, Theme: "auto", DefaultView: "overview", Mouse: true,
	})}
	h.send(tea.WindowSizeMsg{Width: width, Height: height})
	h.run(h.m.load())
	return h
}

func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	h.run(cmd)
	h.checkFrame()
}

func (h *harness) run(cmd tea.Cmd) {
	h.t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.QuitMsg:
		h.quit = true
	default:
		h.send(msg)
	}
}

// checkFrame asserts the invariant every frame must satisfy: it fills the
// terminal exactly, so nothing wraps or leaves stale cells.
func (h *harness) checkFrame() {
	h.t.Helper()
	lines := strings.Split(h.m.View().Content, "\n")
	if len(lines) != h.m.height {
		h.t.Fatalf("%dx%d: frame has %d lines", h.m.width, h.m.height, len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != h.m.width {
			h.t.Fatalf("%dx%d: line %d is %d cells wide: %q", h.m.width, h.m.height, i, w, ansi.Strip(l))
		}
	}
}

func press(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func (h *harness) keys(ks ...string) {
	h.t.Helper()
	for _, k := range ks {
		h.send(press(k))
	}
}

func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		h.keys(string(r))
	}
}

func (h *harness) screen() string { return ansi.Strip(h.m.View().Content) }

func (h *harness) wants(subs ...string) {
	h.t.Helper()
	for _, s := range subs {
		if !strings.Contains(h.screen(), s) {
			h.t.Fatalf("screen lacks %q:\n%s", s, h.screen())
		}
	}
}

func (h *harness) lacks(s string) {
	h.t.Helper()
	if strings.Contains(h.screen(), s) {
		h.t.Fatalf("screen should not contain %q:\n%s", s, h.screen())
	}
}

func TestCreateFirstProject(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 30)
	h.wants("No projects yet", "Workspace")
	h.keys("n", "enter")
	h.wants("name is required")
	h.typeText("Quiet qn?") // letters that are shortcuts elsewhere
	h.keys("tab")
	h.typeText("Site rebuild")
	h.keys("enter")
	h.wants("Created Quiet qn?", "Site rebuild", "quiet-qn", "Planning")
	if ps, err := h.svc.List(t.Context()); err != nil || len(ps) != 1 || ps[0].Description != "Site rebuild" {
		t.Fatalf("stored projects = %+v, %v", ps, err)
	}
	h.keys("esc")
	h.wants("1 planning")
	if h.quit {
		t.Fatal("typing q in a form quit the app")
	}
}

func TestFailedSaveKeepsTheForm(t *testing.T) {
	t.Parallel()
	h := start(t, 100, 30)
	h.keys("n")
	h.typeText("Precious")
	_ = h.db.Close()
	h.keys("enter")
	h.wants("Could not save", "Precious")
	h.keys("esc", "r")
	h.wants("Could not load projects")
}

func TestQuitWaitsForSaveInFlight(t *testing.T) {
	t.Parallel()
	h := start(t, 100, 30)
	h.keys("n")
	h.typeText("Late")
	_, save := h.m.Update(press("enter")) // the save has started but not finished
	h.wants("Saving…")
	if _, again := h.m.Update(press("enter")); again != nil {
		t.Fatal("a second enter submitted twice")
	}
	h.keys("ctrl+c")
	if h.quit {
		t.Fatal("quit before the save finished")
	}
	h.run(save)
	if ps, _ := h.svc.List(t.Context()); !h.quit || len(ps) != 1 {
		t.Fatalf("quit = %v, projects = %d", h.quit, len(ps))
	}
}

func TestNavigationAndHistory(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 40, "Alpha", "Beta")
	h.keys("j", "enter") // second project on the overview
	h.wants("About Beta")
	h.keys("h", "G", "enter")
	h.wants("Archived projects, ready", "Not built yet")
	h.keys("esc")
	h.wants("About Beta")
	h.keys("esc")
	h.wants("2 planning")
	h.keys("esc") // nothing left to go back to
	h.wants("2 planning")
	h.keys("q")
	if !h.quit {
		t.Fatal("q did not quit")
	}
}

func TestEverySidebarDestinationOpens(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 40, "Alpha")
	l := h.m.layout()
	for _, item := range h.m.page(sidebar, l).Items {
		if item.Route.Kind == screens.NewProject {
			continue
		}
		h.m.focus, h.m.selected[sidebar] = sidebar, item.Route
		h.keys("enter")
		if h.m.route != item.Route || h.m.focus != mainPanel {
			t.Errorf("%v: route = %v, focus = %v", item.Route, h.m.route, h.m.focus)
		}
		if p := h.m.page(mainPanel, h.m.layout()); p.Title == "" {
			t.Errorf("%v has no title", item.Route)
		}
	}
}

func TestStaleLoadIsIgnored(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 30, "Alpha")
	h.send(messages.ProjectsLoaded{Seq: h.m.loadSeq - 1})
	h.wants("Alpha")
}

func TestSelectionFollowsProjectAcrossReload(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 30, "Beta", "Gamma")
	h.keys("j") // Gamma
	if _, err := h.svc.Create(t.Context(), "Alpha", ""); err != nil {
		t.Fatal(err)
	}
	h.keys("r", "enter")
	h.wants("About Gamma")
}

func TestPanelsAcrossWidths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		width   int
		visible [panelCount]bool // with the main panel focused
	}{
		{120, [panelCount]bool{true, true, true}},
		{110, [panelCount]bool{true, true, true}},
		{109, [panelCount]bool{true, true, false}},
		{72, [panelCount]bool{true, true, false}},
		{71, [panelCount]bool{false, true, false}},
	} {
		h := start(t, tc.width, 24, "Alpha")
		for p := range panelCount {
			h.m.focus = mainPanel
			if got := h.m.layout().visible(p); got != tc.visible[p] {
				t.Errorf("width %d: panel %d visible = %v", tc.width, p, got)
			}
			h.m.focus = p
			if !h.m.layout().visible(p) {
				t.Errorf("width %d: focused panel %d is hidden", tc.width, p)
			}
		}
		// The details toggle always changes what is on screen, and undoes itself.
		h.m.focus = mainPanel
		before := h.screen()
		h.keys("]")
		if h.screen() == before {
			t.Errorf("width %d: ] did nothing", tc.width)
		}
		h.keys("]")
		if h.screen() != before {
			t.Errorf("width %d: ] twice did not restore the layout", tc.width)
		}
	}
}

func TestResizeMatrix(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 30, "Aurora", strings.Repeat("Long name ", 11), "日本語プロジェクト 🚀 emoji", "हिन्दी नोट")
	for i := range 40 {
		if _, err := h.svc.Create(t.Context(), fmt.Sprintf("Bulk %02d", i), "tab\there\n\nparagraph"); err != nil {
			t.Fatal(err)
		}
	}
	h.keys("r")
	sweep := func(name string) {
		t.Helper()
		for _, w := range []int{1, 5, 39, 40, 41, 71, 72, 73, 109, 110, 111, 240} {
			for _, height := range []int{1, 2, 11, 12, 13, 24, 70} {
				for p := range panelCount {
					h.m.focus = p
					h.send(tea.WindowSizeMsg{Width: w, Height: height}) // checks the frame
				}
			}
		}
		if t.Failed() {
			t.Fatalf("while showing %s", name)
		}
	}
	sweep("overview")
	for _, p := range h.m.projects[:4] {
		h.m.show(screens.Route{Kind: screens.Project, ProjectID: p.ID})
		sweep(p.Name)
	}
	h.m.show(screens.Route{Kind: screens.Calendar})
	sweep("a planned screen")
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.keys("?")
	sweep("help")
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.keys("?", "n")
	h.typeText(strings.Repeat("wide 語 ", 20))
	sweep("form")
}

func TestScrollingKeepsSelectionVisible(t *testing.T) {
	t.Parallel()
	var names []string
	for i := range 40 {
		names = append(names, fmt.Sprintf("Item%02d", i))
	}
	h := start(t, 60, 14, names...)
	h.keys("G")
	h.wants("▌ ● Item39")
	h.keys("g")
	h.wants("▌ ● Item00")
}

func TestTheme(t *testing.T) {
	t.Parallel()
	h := start(t, 100, 24)
	h.send(tea.BackgroundColorMsg{Color: color.White})
	if h.m.dark || h.m.View().BackgroundColor != nil {
		t.Fatal("auto theme should follow a light terminal and keep its background")
	}
	h.keys("t")
	if !h.m.dark || h.m.View().BackgroundColor == nil {
		t.Fatal("a dark theme on a light terminal must set the background")
	}
	h.send(tea.BackgroundColorMsg{Color: color.White})
	if !h.m.dark {
		t.Fatal("a manual choice was overridden")
	}
}

func TestMouse(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 30, "Alpha", "Beta")
	click := func(x int, text string) {
		t.Helper()
		for y, line := range strings.Split(h.screen(), "\n") {
			if strings.Contains(ansi.Cut(line, x-2, x+20), text) {
				h.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				return
			}
		}
		t.Fatalf("no %q at column %d:\n%s", text, x, h.screen())
	}
	click(6, "Calendar")
	h.wants("Due dates and daily notes")
	h.keys("esc")
	click(34, "Beta")
	h.wants("2 planning")
	click(34, "Beta")
	h.wants("About Beta")
	h.send(tea.MouseClickMsg{X: 119, Y: 29, Button: tea.MouseLeft}) // the status bar
	h.keys("?")
	h.send(tea.MouseClickMsg{X: 6, Y: 3, Button: tea.MouseLeft}) // covered by help
	h.keys("?")
	h.wants("About Beta")
}

func TestHelpListsEveryKey(t *testing.T) {
	t.Parallel()
	h := start(t, 120, 40)
	h.keys("?")
	h.wants("enter", "esc", "tab", "shift+tab", "j/k", "h/l", "new project", "quit from anywhere")
	h.keys("q")
	if h.quit {
		t.Fatal("q in help should close help")
	}
	h.lacks("Keyboard shortcuts")
}
