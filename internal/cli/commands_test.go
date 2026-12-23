package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (s sandbox) json(into any, args ...string) {
	s.t.Helper()
	out := s.must(append(args, "--json")...)
	if err := json.Unmarshal([]byte(out), into); err != nil {
		s.t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func (s sandbox) fails(want string, args ...string) {
	s.t.Helper()
	if _, err := s.run(args...); err == nil || !strings.Contains(err.Error(), want) {
		s.t.Errorf("%v: error = %v, want %q", args, err, want)
	}
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

func TestTaskCommands(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.must("project", "create", "Aurora")
	var a, sub taskJSON
	s.json(&a, "task", "add", "Draft layout", "--project", "aurora", "--due", "today", "-p", "high", "-t", "ui", "-t", "web")
	if *a.Project != "aurora" || a.Priority != 3 || len(a.Tags) != 2 || a.DueDate == nil {
		t.Errorf("added = %+v", a)
	}
	s.json(&sub, "task", "add", "Pick colors", "--parent", shortID(a.ID))
	if sub.ParentID == nil || *sub.ParentID != a.ID || *sub.Project != "aurora" {
		t.Errorf("subtask = %+v", sub)
	}
	contains(t, s.must("task", "list", "--today"), "Draft layout", shortID(a.ID))
	contains(t, s.must("task", "list", "--project", "aurora"), "  Pick colors")
	contains(t, s.must("task", "list", "-f", "#ui !high"), "Draft layout")
	contains(t, s.must("task", "show", shortID(a.ID)), "Priority  High", "Tags      ui, web")

	s.must("task", "edit", shortID(a.ID), "--title", "Final layout", "--due", "", "--project", "")
	s.json(&a, "task", "show", a.ID)
	if a.Title != "Final layout" || a.DueDate != nil || a.Project != nil || a.Priority != 3 {
		t.Errorf("edited = %+v", a)
	}
	contains(t, s.must("task", "done", shortID(a.ID), shortID(sub.ID)), "Completed", "Final layout", "Pick colors")
	contains(t, s.must("task", "list", "--completed"), "Final layout")
	contains(t, s.must("task", "reopen", a.ID), "Reopened")

	s.fails("Pass --yes", "task", "delete", a.ID)
	s.must("task", "delete", a.ID, "--yes")
	s.fails("no task", "task", "show", a.ID)
	s.fails("no project", "task", "add", "x", "--project", "nope")
	s.fails("due date", "task", "add", "x", "--due", "someday")
	s.fails("priority", "task", "add", "x", "-p", "huge")
	s.fails("none of the others", "task", "list", "--today", "--overdue")
}

func TestNoteCommands(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "in.md")
	if err := os.WriteFile(file, []byte("Text about [[Plan]]"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.must("note", "new", "Ideas", "--file", file, "-t", "ui")
	if out := s.must("note", "show", "ideas"); out != "Text about [[Plan]]\n" {
		t.Errorf("show = %q", out)
	}
	contains(t, s.must("note", "list"), "Ideas")
	contains(t, s.must("search", "abou"), "note", "Ideas", "Text about")
	contains(t, s.must("tag", "list"), "ui")
	s.must("tag", "rename", "ui", "design")
	contains(t, s.must("tag", "list"), "design")
	s.must("tag", "delete", "#design", "-y")

	s.must("note", "attachment", "add", "Ideas", file)
	contains(t, s.must("note", "attachment", "list", "Ideas"), "in.md")
	saved := filepath.Join(dir, "out.md")
	s.must("note", "attachment", "save", "Ideas", "in.md", saved)
	if body, _ := os.ReadFile(saved); string(body) != "Text about [[Plan]]" {
		t.Errorf("attachment = %q", body)
	}
	s.fails("exists", "note", "attachment", "save", "Ideas", "in.md", saved)
	s.must("note", "attachment", "delete", "Ideas", "in.md", "-y")

	s.must("note", "archive", "Ideas")
	if out := s.must("note", "list"); strings.Contains(out, "Ideas") {
		t.Errorf("archived note is listed: %s", out)
	}
	s.must("note", "restore", "Ideas")
	s.must("note", "new", "Ideas")
	s.fails("matches several notes", "note", "show", "Ideas")

	var day noteJSON
	s.json(&day, "daily", "2026-12-23")
	if day.DailyDate == nil || *day.DailyDate != "2026-12-23" || day.Content == nil {
		t.Errorf("daily = %+v", day)
	}
}

func TestProjectEditAndArchive(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	s.must("project", "create", "Aurora", "--status", "active", "--color", "green", "--due", "2026-12-31")
	s.must("project", "edit", "aurora", "--name", "Borealis", "-p", "low")
	contains(t, s.must("project", "list"), "Borealis", "Active", "Low", "2026-12-31")
	s.fails("start", "project", "edit", "aurora", "--start", "2027-01-01")
	s.must("project", "archive", "aurora")
	if out := s.must("project", "list"); strings.Contains(out, "Borealis") {
		t.Errorf("archived project is listed: %s", out)
	}
	contains(t, s.must("project", "list", "--all"), "Archived")
	s.must("project", "restore", "aurora")
	contains(t, s.must("project", "list"), "Borealis")
}

func TestPortability(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	s.must("project", "create", "Aurora")
	s.must("task", "add", "Ship", "-P", "aurora")
	s.must("note", "new", "Ideas", "-P", "aurora", "-c", "Hello")
	s.must("daily", "2026-12-23")

	s.must("backup", "create", path("copy.db"))
	s.fails("exist", "backup", "create", path("copy.db"))
	s.must("export", "json", path("all.json"))
	s.fails("exist", "export", "json", path("all.json"))
	s.must("export", "markdown", path("md"))
	s.fails("empty", "export", "markdown", path("md"))
	if _, err := os.Stat(filepath.Join(path("md"), "Daily Notes/2026/12/2026-12-23.md")); err != nil {
		t.Error(err)
	}

	other := newSandbox(t)
	contains(t, other.must("import", "json", path("all.json")), "1 projects, 1 tasks and 2 notes")
	contains(t, other.must("task", "list"), "Ship", "aurora")
	contains(t, other.must("import", "json", path("all.json")), "Imported 0 projects")

	third := newSandbox(t)
	contains(t, third.must("import", "markdown", path("md")), "Imported 2 notes")
	contains(t, third.must("note", "show", "Ideas"), "Hello")

	s.must("note", "delete", "Ideas", "-y")
	s.fails("Pass --yes", "backup", "restore", path("copy.db"))
	contains(t, s.must("backup", "restore", path("copy.db"), "--yes"), "previous data")
	contains(t, s.must("note", "show", "Ideas"), "Hello")
	contains(t, s.must("backup", "list"), ".db")
	contains(t, s.must("doctor"), "ok ", "t.db")
	if out := s.must("doctor"); strings.Contains(out, "FAIL") {
		t.Error(out)
	}
	if err := os.WriteFile(path("junk.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.run("backup", "restore", path("junk.db"), "--yes"); err == nil {
		t.Error("restored junk")
	}
	contains(t, s.must("note", "show", "Ideas"), "Hello")
}
