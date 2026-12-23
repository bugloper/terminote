package app

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	coreapp "github.com/bugloper/terminote/internal/app"
	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/infrastructure/database"
	"github.com/bugloper/terminote/internal/infrastructure/markdown"
	"github.com/bugloper/terminote/internal/tui/screens"
)

type fakeClipboard struct{ text string }

func (c *fakeClipboard) Read() (string, error) { return c.text, nil }
func (c *fakeClipboard) Write(s string) error  { c.text = s; return nil }

// harness drives the real model over a real database. Commands run in
// goroutines, as under Bubble Tea; synctest makes time pass only on request.
type harness struct {
	t    *testing.T
	m    *Model
	app  *coreapp.App
	msgs chan tea.Msg
	quit bool
}

func inBubble(t *testing.T, settings string, fn func(t *testing.T, h *harness)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		body := fmt.Sprintf("timezone: UTC\ndatabase:\n  path: '%s'\nbackup:\n  directory: '%s'\n%s",
			filepath.Join(dir, "t.db"), filepath.Join(dir, "backups"), settings)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path, true)
		if err != nil {
			t.Fatal(err)
		}
		a, err := coreapp.Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		h := &harness{t: t, app: a, msgs: make(chan tea.Msg, 10000)}
		h.m = New(ctx, Options{
			Projects: a.Projects, Milestones: a.Milestones, Tasks: a.Tasks, Notes: a.Notes, Tags: a.Tags,
			Library: a.Library, Search: a.Search, Backup: a.Backup, Workspace: a.Workspace, Config: cfg,
			Logger: a.Logger, Clipboard: &fakeClipboard{}, Render: markdown.Render, Now: time.Now,
		})
		defer func() {
			time.Sleep(time.Minute) // let every timer fire
			synctest.Wait()
			cancel()
			if err := a.Close(); err != nil {
				t.Error(err)
			}
		}()
		h.start(h.m.Init())
		h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
		fn(t, h)
	})
}

func (h *harness) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				h.start(c)
			}
		default:
			h.msgs <- msg
		}
	}()
}

// settle runs everything that does not wait for time to pass.
func (h *harness) settle() {
	for {
		synctest.Wait()
		select {
		case msg := <-h.msgs:
			if _, ok := msg.(tea.QuitMsg); ok {
				h.quit = true
				continue
			}
			_, cmd := h.m.Update(msg)
			h.start(cmd)
		default:
			return
		}
	}
}

func (h *harness) send(msgs ...tea.Msg) {
	for _, msg := range msgs {
		_, cmd := h.m.Update(msg)
		h.start(cmd)
	}
	h.settle()
}

func (h *harness) wait(d time.Duration) {
	time.Sleep(d)
	h.settle()
}

var special = map[string]tea.KeyPressMsg{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown},
	"left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight}, "space": {Code: tea.KeySpace, Text: " "},
	"backspace": {Code: tea.KeyBackspace}, "pgdown": {Code: tea.KeyPgDown}, "pgup": {Code: tea.KeyPgUp},
	"shift+right": {Code: tea.KeyRight, Mod: tea.ModShift}, "home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd},
}

func keyOf(s string) tea.KeyPressMsg {
	if k, ok := special[s]; ok {
		return k
	}
	if c, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func (h *harness) press(keys ...string) {
	for _, k := range keys {
		h.send(keyOf(k))
	}
}

func (h *harness) typed(s string) {
	for _, r := range s {
		if r == '\n' {
			h.press("enter")
		} else if r == ' ' {
			h.press("space")
		} else {
			h.press(string(r))
		}
	}
}

func (h *harness) screen() string { return ansi.Strip(h.m.render()) }

func (h *harness) sees(wants ...string) {
	h.t.Helper()
	s := h.screen()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			h.t.Fatalf("screen lacks %q:\n%s", w, s)
		}
	}
}

func (h *harness) lacks(wants ...string) {
	h.t.Helper()
	s := h.screen()
	for _, w := range wants {
		if strings.Contains(s, w) {
			h.t.Fatalf("screen shows %q:\n%s", w, s)
		}
	}
}

func (h *harness) checkSize() {
	h.t.Helper()
	lines := strings.Split(h.m.render(), "\n")
	if len(lines) != h.m.height {
		h.t.Fatalf("%dx%d %v: %d lines", h.m.width, h.m.height, h.m.route, len(lines))
	}
	for i, l := range lines {
		if strings.ContainsFunc(ansi.Strip(l), unicode.IsControl) {
			h.t.Fatalf("%dx%d %v: line %d contains a control character: %q", h.m.width, h.m.height, h.m.route, i, l)
		}
		if w := ansi.StringWidth(l); w != h.m.width {
			h.t.Fatalf("%dx%d %v: line %d is %d wide:\n%s", h.m.width, h.m.height, h.m.route, i, w, h.screen())
		}
	}
}

func (h *harness) ok(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) content(id string) string {
	h.t.Helper()
	n, err := h.app.Notes.Get(h.t.Context(), id)
	h.ok(err)
	return n.Content
}

func (h *harness) newNote(title, content string) note.Note {
	h.t.Helper()
	n, err := h.app.Notes.Create(h.t.Context(), title, "", content, nil)
	h.ok(err)
	h.press("r")
	return n
}

func (h *harness) open(k screens.Kind, id string) {
	h.start(h.m.navigate(screens.Route{Kind: k, ID: id}))
	h.settle()
}

// seed fills the workspace with one of everything.
func (h *harness) seed() (projectID, taskID, noteID string) {
	h.t.Helper()
	ctx, today := h.t.Context(), h.app.Today()
	p, err := h.app.Projects.CreateWith(ctx, func(p *project.Project) {
		p.Name, p.Description, p.DueDate = "Aurora", "Website and docs", &today
	})
	h.ok(err)
	s, err := h.app.Projects.AddSection(ctx, p.ID, "Design")
	h.ok(err)
	ms, err := h.app.Milestones.Create(ctx, p.ID, "Beta", "", &today)
	h.ok(err)
	yesterday, soon := today.AddDays(-1), today.AddDays(3)
	parent, err := h.app.Tasks.Create(ctx, task.Draft{Title: "Draft layout", Description: "With a\tgrid", ProjectID: p.ID, SectionID: s.ID, MilestoneID: ms.ID, DueDate: &today, Priority: 3, Tags: []string{"ui"}})
	h.ok(err)
	_, err = h.app.Tasks.Create(ctx, task.Draft{Title: "Pick colors", ParentID: parent.ID})
	h.ok(err)
	_, err = h.app.Tasks.Create(ctx, task.Draft{Title: "Pay invoice", DueDate: &yesterday, Priority: 4})
	h.ok(err)
	_, err = h.app.Tasks.Create(ctx, task.Draft{Title: "हिन्दी 日本語 👩‍👩‍👧 " + strings.Repeat("long ", 30), DueDate: &soon})
	h.ok(err)
	n, err := h.app.Notes.Create(ctx, "Ideas", p.ID, "# Ideas\n\nSee [[Missing]] and [[Plan]].\n\n- [ ] one\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\n\tx := 1\t// note\n```\n", []string{"ui"})
	h.ok(err)
	_, err = h.app.Notes.Create(ctx, "Plan", "", "Back to [[Ideas]]", nil)
	h.ok(err)
	_, err = h.app.Notes.Daily(ctx, today)
	h.ok(err)
	old, err := h.app.Projects.Create(ctx, "Old one", "")
	h.ok(err)
	_, err = h.app.Projects.SetArchived(ctx, old.ID, true)
	h.ok(err)
	h.press("r")
	return p.ID, parent.ID, n.ID
}

func TestFirstRunToFinishedTask(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.sees("Welcome", "New project")
		h.press("P")
		h.typed("Aurora")
		h.press("enter")
		h.sees("Created Aurora", "No tasks yet", "New section")
		h.press("S")
		h.typed("Design")
		h.press("enter")
		h.sees("DESIGN")
		h.press("n")
		h.typed("Draft layout")
		h.press("enter")
		h.sees("○ Draft layout", "0/1")
		h.press("a") // the new task is selected
		h.typed("Pick colors")
		h.press("enter")
		h.sees("Pick colors", "0/2")
		h.press("G", "space") // the subtask is last
		h.sees("✓ Pick colors", "1/2")
		h.press("space")
		h.sees("○ Pick colors", "0/2")
	})
}

func TestScreensShowTheirContent(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		p, tk, n := h.seed()
		h.open(screens.Overview, "")
		h.sees("1 overdue", "OVERDUE", "Pay invoice", "TODAY", "Draft layout", "NEXT 7 DAYS", "PROJECTS", "RECENT NOTES")
		h.open(screens.Today, "")
		h.sees("Pay invoice", "1d late", "Draft layout", "Daily note for")
		h.lacks("long long")
		h.open(screens.Project, p)
		h.sees("Website and docs", "DESIGN", "Pick colors", "Beta", "Ideas", "0/2")
		h.open(screens.Task, tk)
		h.sees("With a    grid", "Pick colors", "Section    Design", "Milestone  Beta", "#ui")
		h.open(screens.Note, n)
		h.sees("# Ideas", "not created", "→ Plan", "LINKS TO", "words")
		h.open(screens.Tags, "")
		h.sees("ui", "1 note  1 task")
		h.open(screens.Archived, "")
		h.sees("Old one")
		h.open(screens.Daily, "")
		h.sees("Daily note for")
		h.open(screens.Settings, "")
		h.sees("Theme", "Vim keys", "Backups")
		h.open(screens.Calendar, "")
		h.sees("January 2000", "Draft layout")
		h.press("right", "enter")
		h.sees("2 January 2000", "Nothing due")
		h.open(screens.Tasks, "")
		h.press("v", "v", "v")
		h.sees("Pay invoice")
		h.lacks("Draft layout")
	})
}

func TestEverySizeOfEveryScreen(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		p, tk, n := h.seed()
		routes := []screens.Route{
			{Kind: screens.Project, ID: p}, {Kind: screens.Task, ID: tk}, {Kind: screens.Note, ID: n},
			{Kind: screens.Day, ID: h.app.Today().String()}, {Kind: screens.Task, ID: "gone"},
		}
		for _, k := range []screens.Kind{screens.Overview, screens.Today, screens.Tasks, screens.Notes, screens.Calendar, screens.Tags, screens.Daily, screens.Archived, screens.Settings} {
			routes = append(routes, screens.Route{Kind: k})
		}
		sizes := [][2]int{{1, 1}, {10, 3}, {24, 8}, {30, 8}, {40, 10}, {60, 15}, {80, 24}, {99, 30}, {100, 30}, {120, 40}, {200, 60}, {400, 100}}
		for _, r := range routes {
			h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
			h.open(r.Kind, r.ID)
			for _, mode := range []string{"edit", "preview", "split"} {
				if h.m.doc != nil {
					h.m.doc.mode = mode
				} else if mode != "edit" {
					break
				}
				for _, s := range sizes {
					h.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
					for range panelCount {
						h.checkSize()
						h.press("tab")
					}
				}
			}
		}
		h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
		h.open(screens.Project, p)
		for _, open := range []string{"T", "P", "N", "?", "ctrl+p", "/", "d"} {
			h.press(open)
			for _, s := range sizes {
				h.send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
				h.checkSize()
			}
			h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
			h.press("esc")
		}
	})
}

func TestAutosave(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		n := h.newNote("Log", "")
		h.open(screens.Note, n.ID)
		h.typed("Hello")
		h.sees("● Unsaved")
		if got := h.content(n.ID); got != "" {
			t.Fatalf("saved before the pause: %q", got)
		}
		h.wait(time.Second)
		if got := h.content(n.ID); got != "Hello" {
			t.Fatalf("after the pause: %q", got)
		}
		h.sees("Saved 00:00")
		// Steady typing with no pause is still saved now and then.
		for range 100 {
			h.typed("x")
			h.wait(100 * time.Millisecond)
		}
		if got := h.content(n.ID); len(got) < 40 {
			t.Fatalf("steady typing was not saved: %q", got)
		}
	})
}

func TestLeavingANoteSavesIt(t *testing.T) {
	t.Parallel()
	inBubble(t, "editor:\n  autosave: false\n", func(t *testing.T, h *harness) {
		n := h.newNote("Log", "")
		h.open(screens.Note, n.ID)
		h.typed("Kept")
		h.wait(time.Minute)
		if got := h.content(n.ID); got != "" {
			t.Fatalf("autosave is off but saved %q", got)
		}
		h.press("esc", "esc") // stop writing, then go back
		if h.m.route.Kind == screens.Note {
			t.Fatal("still on the note")
		}
		if got := h.content(n.ID); got != "Kept" {
			t.Fatalf("content = %q", got)
		}
		if len(h.m.docs) != 0 {
			t.Error("the closed note is still held")
		}
	})
}

func TestQuitSavesFirst(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"ctrl+c", "q"} {
		t.Run(k, func(t *testing.T) {
			inBubble(t, "", func(t *testing.T, h *harness) {
				n := h.newNote("Log", "")
				h.open(screens.Note, n.ID)
				h.typed("Last words")
				if k == "q" {
					h.press("esc")
				}
				h.press(k)
				if !h.quit {
					t.Fatal("did not quit")
				}
				if got := h.content(n.ID); got != "Last words" {
					t.Fatalf("content = %q", got)
				}
			})
		})
	}
}

// brokenNotes fails to save while broken is set.
type brokenNotes struct {
	note.Repository
	broken atomic.Bool
}

func (r *brokenNotes) SaveContent(ctx context.Context, id, content string, revision int, now time.Time) (int, error) {
	if r.broken.Load() {
		return 0, errors.New("disk full")
	}
	return r.Repository.SaveContent(ctx, id, content, revision, now)
}

func (h *harness) breakable() *brokenNotes {
	h.t.Helper()
	db, err := database.Open(h.t.Context(), h.m.cfg.Database.Path, time.Second)
	h.ok(err)
	h.t.Cleanup(func() { _ = db.Close() })
	repo := &brokenNotes{Repository: database.NewNoteRepository(db)}
	h.m.opts.Notes = notes.New(repo, h.app.Workspace.ID, "", time.Now)
	return repo
}

func TestFailedSaveKeepsTextAndRetries(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		repo := h.breakable()
		n := h.newNote("Log", "")
		h.open(screens.Note, n.ID)
		repo.broken.Store(true)
		h.typed("Precious")
		h.wait(time.Second)
		h.sees("Not saved, retrying", "Precious")
		h.press("esc", "esc") // leaving does not drop it either
		h.open(screens.Note, n.ID)
		h.sees("Precious")
		repo.broken.Store(false)
		h.wait(10 * time.Second)
		if got := h.content(n.ID); got != "Precious" {
			t.Fatalf("content = %q", got)
		}
	})
}

func TestQuitWithBrokenStorageWritesARecoveryFile(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		repo := h.breakable()
		n := h.newNote("Log", "")
		h.open(screens.Note, n.ID)
		repo.broken.Store(true)
		h.typed("Precious")
		h.press("ctrl+c")
		if h.quit {
			t.Fatal("quit although the text is not saved")
		}
		h.sees("recovery file")
		h.press("ctrl+c")
		if !h.quit {
			t.Fatal("the second ctrl+c did not quit")
		}
		err := h.m.rescue()
		if err == nil || !strings.Contains(err.Error(), "recovered-"+n.ID) {
			t.Fatalf("rescue = %v", err)
		}
		files, _ := filepath.Glob(filepath.Join(filepath.Dir(h.m.cfg.Database.Path), "recovered-*.md"))
		if len(files) != 1 {
			t.Fatalf("recovery files: %v", files)
		}
		body, err := os.ReadFile(files[0])
		h.ok(err)
		if string(body) != "Precious" {
			t.Fatalf("recovered %q", body)
		}
	})
}

func TestRescueSavesWhenTheProgramEndsAbruptly(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		n := h.newNote("Log", "")
		h.open(screens.Note, n.ID)
		h.typed("Unsaved")
		h.ok(h.m.rescue())
		if got := h.content(n.ID); got != "Unsaved" {
			t.Fatalf("content = %q", got)
		}
	})
}

func TestOutsideChanges(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		n := h.newNote("Log", "one")
		h.open(screens.Note, n.ID)
		stored, err := h.app.Notes.Get(t.Context(), n.ID)
		h.ok(err)
		_, err = h.app.Notes.Save(t.Context(), stored, "two")
		h.ok(err)
		h.press("r")
		h.sees("two") // nothing was being edited, so the new text appears

		h.press("enter")
		h.typed("mine ")
		stored, err = h.app.Notes.Get(t.Context(), n.ID)
		h.ok(err)
		_, err = h.app.Notes.Save(t.Context(), stored, "theirs")
		h.ok(err)
		h.wait(time.Second)
		h.sees("changed or deleted elsewhere", "mine two")
		if got := h.content(n.ID); got != "theirs" {
			t.Errorf("their version = %q", got)
		}
		if h.m.route.ID == n.ID || h.content(h.m.route.ID) != "mine two" {
			t.Errorf("my version was not kept in a copy")
		}
	})
}

func TestNoteModesAndLinks(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		_, _, n := h.seed()
		h.open(screens.Note, n)
		h.press("ctrl+e")
		h.sees("Preview", "[ ] one")
		h.lacks("- [ ] one")
		h.send(tea.WindowSizeMsg{Width: 200, Height: 40})
		h.press("ctrl+e")
		h.sees("- [ ] one", "│ [ ] one")
		h.press("ctrl+e", "enter", "down", "down")
		for range 6 {
			h.press("right")
		}
		h.press("ctrl+g") // [[Missing]] is created on demand
		h.sees("Created Missing")
		h.press("esc", "esc")
		h.press("G")
		if h.m.route.ID != n {
			t.Fatalf("back went to %v", h.m.route)
		}
		h.lacks("not created")
	})
}

func TestSearchAndPalette(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.seed()
		h.press("/")
		h.typed("layo")
		h.sees("Draft layout", "task")
		h.press("enter")
		if h.m.route.Kind != screens.Task {
			t.Fatalf("route = %v", h.m.route)
		}
		h.press("/")
		h.sees("layo", "recent")
		h.typed("zzzz")
		h.sees("No results")
		h.press("esc", "ctrl+p")
		h.typed("opcal")
		h.press("enter")
		if h.m.route.Kind != screens.Calendar {
			t.Fatalf("route = %v", h.m.route)
		}
		h.press("ctrl+p")
		if item, _ := h.m.picker.Current(); item.Label != "Open Calendar" {
			t.Errorf("first command = %q, want the one used last", item.Label)
		}
		h.typed("aurora")
		h.press("enter")
		if h.m.route.Kind != screens.Project {
			t.Fatalf("route = %v", h.m.route)
		}
		h.press("ctrl+p")
		h.typed("create backup")
		h.press("enter")
		h.sees("Backup saved to")
		h.press("ctrl+p")
		h.typed("export")
		h.press("enter")
		h.sees("Exported to")
	})
}

func TestBulkCompleteAndDelete(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.seed()
		h.open(screens.Tasks, "")
		h.press("g", "m", "m")
		h.sees("2 tasks marked")
		h.press("space")
		h.sees("Completed 2 tasks")
		h.press("g", "d")
		h.sees("Please confirm", "Delete")
		before := len(h.m.data.Tasks)
		h.press("n")
		if len(h.m.data.Tasks) != before {
			t.Fatal("deleted despite the answer no")
		}
		h.press("d", "y")
		if len(h.m.data.Tasks) >= before {
			t.Fatal("not deleted")
		}
	})
}

func TestFormKeepsInputOnError(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.press("T")
		h.typed("Call")
		h.press("tab", "tab", "tab", "tab")
		h.typed("nonsense")
		h.press("enter")
		h.sees("Call", "nonsense", "start date")
		h.press("esc")
		h.sees("esc again")
		h.press("esc")
		if h.m.form != nil || len(h.m.data.Tasks) != 0 {
			t.Fatal("the form was not discarded")
		}
	})
}

func TestSettingsPersist(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.open(screens.Settings, "")
		h.press("g")
		for range 6 {
			h.press("j")
		}
		h.press("enter")
		h.sees("Setting saved")
		cfg, err := config.Load(h.m.cfg.Path(), true)
		h.ok(err)
		if !cfg.Editor.Vim {
			t.Error("vim was not stored")
		}
	})
}

func TestMouse(t *testing.T) {
	t.Parallel()
	inBubble(t, "", func(t *testing.T, h *harness) {
		h.seed()
		clickOn := func(text string) {
			t.Helper()
			for y, l := range strings.Split(h.screen(), "\n") {
				if x, _, ok := strings.Cut(l, text); ok {
					h.send(tea.MouseClickMsg{X: ansi.StringWidth(x), Y: y, Button: tea.MouseLeft})
					return
				}
			}
			t.Fatalf("%q is not on screen", text)
		}
		clickOn("All Notes")
		if h.m.route.Kind != screens.Notes {
			t.Fatalf("route = %v", h.m.route)
		}
		clickOn("≡ Plan")
		clickOn("≡ Plan")
		if h.m.route.Kind != screens.Note {
			t.Fatalf("route = %v", h.m.route)
		}
		clickOn("Ideas]]")
		if !h.m.writing() {
			t.Fatal("a click in the text does not start writing")
		}
		for range 20 {
			h.send(tea.MouseWheelMsg{X: 60, Y: 5, Button: tea.MouseWheelDown})
		}
	})
}

func TestRandomInput(t *testing.T) {
	t.Parallel()
	keys := strings.Fields("a b d e f g h i j k l m n o p r s t v x y A D G J K M N P S T [ ] , . / ? 1 # space enter enter esc esc tab shift+tab up down left right pgup pgdown home end backspace shift+right ctrl+e ctrl+f ctrl+g ctrl+p ctrl+r ctrl+s ctrl+t ctrl+x ctrl+v ctrl+z ctrl+y")
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			inBubble(t, fmt.Sprintf("editor:\n  vim: %v\n", seed%2 == 1), func(t *testing.T, h *harness) {
				h.seed()
				r := rand.New(rand.NewPCG(seed, 1))
				var trail []string
				defer func() {
					if t.Failed() {
						t.Logf("last keys: %v", trail[max(0, len(trail)-40):])
					}
				}()
				for range 1200 {
					switch r.IntN(25) {
					case 0:
						h.send(tea.WindowSizeMsg{Width: 1 + r.IntN(180), Height: 1 + r.IntN(50)})
					case 1:
						h.send(tea.MouseClickMsg{X: r.IntN(180), Y: r.IntN(50), Button: tea.MouseLeft})
					case 2:
						h.send(tea.PasteMsg{Content: "pasted\tx\n[[Plan]] 日本"})
					case 3:
						h.wait(time.Second)
					default:
						k := keys[r.IntN(len(keys))]
						trail = append(trail, k)
						h.press(k)
					}
					h.checkSize()
				}
				if strings.Contains(h.m.notice, "Something went wrong") {
					log, _ := os.ReadFile(filepath.Join(filepath.Dir(h.m.cfg.Database.Path), "terminote.log"))
					t.Errorf("an internal error was reported:\n%s", log)
				}
			})
		})
	}
}
