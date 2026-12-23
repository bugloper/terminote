package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bugloper/terminote/internal/application/dashboard"
	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/infrastructure/filesystem"
)

func openTest(t testing.TB) *App {
	t.Helper()
	a, err := Open(t.Context(), testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (a *App) snap(t *testing.T) *library.Snapshot {
	t.Helper()
	return must(a.Library.Load(t.Context()))
}

func titles(ts []task.Task) string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Title)
	}
	return strings.Join(out, ",")
}

func healthy(t *testing.T, a *App) {
	t.Helper()
	for _, c := range a.Diagnose(t.Context()) {
		if !c.OK {
			t.Errorf("%s: %s", c.Name, c.Detail)
		}
	}
}

func TestTaskLifecycle(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	p1, p2 := must(a.Projects.Create(ctx, "One", "")), must(a.Projects.Create(ctx, "Two", ""))
	sec := must(a.Projects.AddSection(ctx, p1.ID, "Web"))
	ms := must(a.Milestones.Create(ctx, p1.ID, "Launch", "", nil))
	root := must(a.Tasks.Create(ctx, task.Draft{Title: "Root", ProjectID: p1.ID, SectionID: sec.ID, MilestoneID: ms.ID, Tags: []string{"#Go", "go", "ui"}}))
	child := must(a.Tasks.Create(ctx, task.Draft{Title: "Child", ParentID: root.ID}))
	leaf := must(a.Tasks.Create(ctx, task.Draft{Title: "Leaf", ParentID: child.ID}))
	if child.ProjectID != p1.ID || leaf.SectionID != sec.ID || len(root.Tags) != 2 {
		t.Fatalf("placement or tags are wrong: %+v %+v %+v", root, child, leaf)
	}

	ok(t, a.Tasks.SetStatus(ctx, task.Done, root.ID, child.ID))
	got := must(a.Tasks.Get(ctx, root.ID))
	if got.Status != task.Done || got.CompletedAt == nil || len(got.Tags) != 2 {
		t.Errorf("done task = %+v", got)
	}
	if err := a.Tasks.SetStatus(ctx, task.Todo, root.ID, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if must(a.Tasks.Get(ctx, root.ID)).Status != task.Done {
		t.Error("a failed bulk change was partly applied")
	}

	// Another project: the subtree follows, stale references are dropped.
	must(a.Tasks.Edit(ctx, root.ID, func(x *task.Task) { x.ProjectID = p2.ID }))
	for _, id := range []string{root.ID, child.ID, leaf.ID} {
		if x := must(a.Tasks.Get(ctx, id)); x.ProjectID != p2.ID || x.SectionID != "" || x.MilestoneID != "" {
			t.Errorf("%s did not move cleanly: %+v", x.Title, x)
		}
	}
	if _, err := a.Tasks.Edit(ctx, root.ID, func(x *task.Task) { x.SectionID = sec.ID }); err == nil {
		t.Error("a section of another project was accepted")
	}
	// Moving a subtask on its own detaches it.
	must(a.Tasks.Edit(ctx, child.ID, func(x *task.Task) { x.ProjectID = "" }))
	if x := must(a.Tasks.Get(ctx, child.ID)); x.ParentID != "" || x.ProjectID != "" {
		t.Errorf("child = %+v", x)
	}
	ok(t, a.Tasks.Delete(ctx, child.ID))
	if n := len(must(a.Tasks.List(ctx))); n != 1 {
		t.Errorf("%d tasks left, want only the root", n)
	}
	for _, d := range []task.Draft{{Title: " "}, {Title: "x", Tags: []string{"a b"}},
		{Title: "x", StartDate: &domain.Date{Year: 2026, Month: 2, Day: 2}, DueDate: &domain.Date{Year: 2026, Month: 2, Day: 1}}} {
		var invalid *domain.ValidationError
		if _, err := a.Tasks.Create(ctx, d); !errors.As(err, &invalid) {
			t.Errorf("%+v: err = %v", d, err)
		}
	}
	healthy(t, a)
}

func TestReordering(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	p := must(a.Projects.Create(ctx, "P", ""))
	ids := map[string]string{}
	for _, name := range []string{"a", "b", "c"} {
		ids[name] = must(a.Tasks.Create(ctx, task.Draft{Title: name, ProjectID: p.ID})).ID
		must(a.Tasks.Create(ctx, task.Draft{Title: "x" + name})) // interleaved, elsewhere
		must(a.Projects.AddSection(ctx, p.ID, name))
	}
	ok(t, a.Tasks.Move(ctx, ids["c"], -2))
	ok(t, a.Tasks.Move(ctx, ids["a"], 99))
	if got := titles(must(a.Tasks.List(ctx))); got != "c,xa,b,xb,a,xc" {
		t.Errorf("order = %s", got)
	}
	sections := a.snap(t).Sections
	ok(t, a.Projects.MoveSection(ctx, sections[0].ID, 1))
	if s := a.snap(t).Sections; s[0].Name != "b" || s[1].Name != "a" {
		t.Errorf("sections = %v", s)
	}
}

func TestViewsFiltersAndDashboard(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	today := domain.DateOf(time.Now())
	day := func(n int) *domain.Date { d := today.AddDays(n); return &d }
	p := must(a.Projects.Create(ctx, "Site", ""))
	old := must(a.Projects.Create(ctx, "Old", ""))
	add := func(d task.Draft) task.Task { return must(a.Tasks.Create(ctx, d)) }
	add(task.Draft{Title: "late", DueDate: day(-1), ProjectID: p.ID, Priority: domain.PriorityHigh, Tags: []string{"go"}})
	add(task.Draft{Title: "now", DueDate: day(0)})
	add(task.Draft{Title: "starts", StartDate: day(0), DueDate: day(3)})
	add(task.Draft{Title: "soon", DueDate: day(7)})
	add(task.Draft{Title: "far", DueDate: day(8)})
	add(task.Draft{Title: "someday", Description: "Needle here"})
	add(task.Draft{Title: "done", DueDate: day(-5), Status: task.Done, ProjectID: p.ID})
	add(task.Draft{Title: "dropped", DueDate: day(-5), Status: task.Cancelled, ProjectID: p.ID})
	add(task.Draft{Title: "hidden", DueDate: day(-5), ProjectID: old.ID})
	must(a.Projects.SetArchived(ctx, old.ID, true))
	sn := a.snap(t)
	for v, want := range map[task.View]string{
		task.ViewAll: "late,now,starts,soon,far,someday", task.ViewToday: "late,now,starts",
		task.ViewUpcoming: "starts,soon,far", task.ViewOverdue: "late", task.ViewCompleted: "done",
	} {
		if got := titles(sn.FilterTasks(v, task.Filter{}, today)); got != want {
			t.Errorf("%s = %s, want %s", v, got, want)
		}
	}
	for in, want := range map[string]string{
		"#GO": "late", "!high": "late", "@site": "late", "NEEDLE some": "someday", "is:done": "done", "is:cancelled @site": "dropped", "zzz": "",
	} {
		if got := titles(sn.FilterTasks(task.ViewAll, must(task.ParseFilter(in)), today)); got != want {
			t.Errorf("filter %q = %s, want %s", in, got, want)
		}
	}
	if _, err := task.ParseFilter("!huge"); err == nil {
		t.Error("an unknown priority was accepted")
	}
	s := dashboard.Summarise(sn, today, time.Local)
	if titles(s.Overdue) != "late" || titles(s.Today) != "now,starts" || titles(s.Upcoming) != "soon" ||
		titles(s.Completed) != "done" || s.Open != 6 || s.History[dashboard.Days-1] != 1 ||
		len(s.Projects) != 1 || s.Projects[0].Done != 1 || s.Projects[0].Total != 2 {
		t.Errorf("summary = %+v", s)
	}
}

func TestNoteLinksFollowRenamesAndDeletes(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	src := must(a.Notes.Create(ctx, "Source", "", "See [[target]], [[Target#Part|alias]] and [[Ghost]].\n```\n[[NotALink]]\n```\n`[[Nor this]]`", []string{"x"}))
	target := must(a.Notes.Create(ctx, "Target", "", "", []string{"x"}))
	sn := a.snap(t)
	if links := sn.Outgoing(src.ID); len(links) != 2 {
		t.Fatalf("links = %+v", links)
	}
	if b := sn.Backlinks(target.ID); len(b) != 1 || b[0].ID != src.ID {
		t.Errorf("backlinks = %+v", b)
	}
	if r := sn.Related(target.ID, 5); len(r) != 1 || r[0].ID != src.ID {
		t.Errorf("related = %+v", r)
	}

	must(a.Notes.Edit(ctx, target.ID, func(n *note.Note) { n.Title = "Goal" }))
	got := must(a.Notes.Get(ctx, src.ID))
	if !strings.Contains(got.Content, "[[Goal]], [[Goal#Part|alias]] and [[Ghost]]") || !strings.Contains(got.Content, "[[NotALink]]") {
		t.Errorf("content after rename = %q", got.Content)
	}
	if got.Revision != src.Revision+1 {
		t.Errorf("revision = %d", got.Revision)
	}
	ghost := must(a.Notes.Create(ctx, "ghost", "", "", nil)) // creating a note resolves waiting links
	if len(a.snap(t).Backlinks(ghost.ID)) != 1 {
		t.Error("the link to Ghost was not resolved")
	}
	ok(t, a.Notes.Delete(ctx, target.ID))
	for _, l := range a.snap(t).Outgoing(src.ID) {
		if l.TargetTitle == "Goal" && l.TargetID != "" {
			t.Error("a link still points to the deleted note")
		}
	}
	healthy(t, a)
}

func TestSaveNeverOverwritesNewerContent(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	n := must(a.Notes.Create(ctx, "Shared", "", "v1", nil))
	first := must(a.Notes.Save(ctx, n, "mine"))
	if first.Copied || first.Note.Revision != 2 {
		t.Fatalf("first save = %+v", first)
	}
	second := must(a.Notes.Save(ctx, n, "theirs")) // still based on v1
	if !second.Copied || second.Note.Content != "theirs" || must(a.Notes.Get(ctx, n.ID)).Content != "mine" {
		t.Fatalf("conflicting save = %+v", second)
	}
	if again := must(a.Notes.Save(ctx, n, "mine")); again.Copied {
		t.Error("identical text should not produce a copy")
	}
	ok(t, a.Notes.Delete(ctx, n.ID))
	if after := must(a.Notes.Save(ctx, first.Note, "still here")); !after.Copied || must(a.Notes.Get(ctx, after.Note.ID)).Content != "still here" {
		t.Error("text for a deleted note was lost")
	}
}

func TestDailyNoteIsCreatedOnce(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	d := domain.Date{Year: 2026, Month: 12, Day: 23}
	one, two := must(a.Notes.Daily(ctx, d)), must(a.Notes.Daily(ctx, d))
	if one.ID != two.ID || !strings.Contains(one.Content, "## Today's Focus") || one.Title != "2026-12-23" {
		t.Errorf("daily = %+v / %+v", one, two)
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	p := must(a.Projects.Create(ctx, "Café plans", "database layout"))
	must(a.Tasks.Create(ctx, task.Draft{Title: "Pick a database", Tags: []string{"storage"}}))
	n := must(a.Notes.Create(ctx, "Architecture", "", "The database is SQLite.", nil))
	find := func(q string) string {
		t.Helper()
		var kinds []string
		for _, h := range must(a.Search.Search(ctx, q, 20)) {
			kinds = append(kinds, h.Kind)
		}
		slices.Sort(kinds)
		return strings.Join(kinds, ",")
	}
	for q, want := range map[string]string{
		"datab": "note,project,task", "cafe": "project", "stor": "tag", "database sqlite": "note",
		`"`: "", `" OR title:* NEAR(`: "", "": "", "-": "", "data*base)": "",
	} {
		if got := find(q); got != want {
			t.Errorf("search %q = %q, want %q", q, got, want)
		}
	}
	if hits := must(a.Search.Search(ctx, "sqlite", 5)); hits[0].Snippet != "The database is \x02SQLite\x03." {
		t.Errorf("snippet = %q", hits[0].Snippet)
	}
	must(a.Notes.Save(ctx, n, "Now it is prose."))
	must(a.Projects.Edit(ctx, p.ID, func(p *project.Project) { p.Description = "" }))
	if got := find("database"); got != "task" {
		t.Errorf("after edits: %q", got)
	}
	ok(t, a.Notes.Delete(ctx, n.ID))
	if got := find("prose"); got != "" {
		t.Errorf("a deleted note was found: %q", got)
	}
	for i := range 25 {
		ok(t, a.Search.Remember(ctx, search.RecentSearch, fmt.Sprint("q", i)))
		time.Sleep(2 * time.Millisecond) // recents are ordered by millisecond
	}
	if r := must(a.Search.Recent(ctx, search.RecentSearch)); len(r) != 20 || r[0] != "q24" {
		t.Errorf("recents = %v", r)
	}
	healthy(t, a)
}

func TestFuzzy(t *testing.T) {
	t.Parallel()
	got := search.Rank("cp", []string{"Escape plan", "Copy", "Create Project", "Nothing"}, func(s string) string { return s })
	if len(got) != 3 || got[0] != "Create Project" {
		t.Errorf("rank = %v", got)
	}
	if _, ok := search.Fuzzy("a", strings.Repeat("x", 500)+"a"); !ok {
		t.Error("a match in a long text was missed")
	}
}

// fill creates one of everything.
func fill(t *testing.T, a *App) {
	t.Helper()
	ctx := t.Context()
	p := must(a.Projects.Create(ctx, "Full", "desc"))
	due := domain.Date{Year: 2027, Month: 1, Day: 2}
	sec := must(a.Projects.AddSection(ctx, p.ID, "S"))
	ms := must(a.Milestones.Create(ctx, p.ID, "M", "why", &due))
	root := must(a.Tasks.Create(ctx, task.Draft{Title: "Root", ProjectID: p.ID, SectionID: sec.ID, MilestoneID: ms.ID, Tags: []string{"t1"}, DueDate: &due}))
	must(a.Tasks.Create(ctx, task.Draft{Title: "Sub", ParentID: root.ID, Status: task.Done}))
	n := must(a.Notes.Create(ctx, "A/B: note?", p.ID, "Body [[2026-12-23]]\n", []string{"t1", "t2"}))
	must(a.Notes.Create(ctx, "a/b: NOTE?", p.ID, "Clashes on case-insensitive disks", nil))
	must(a.Notes.Daily(ctx, domain.Date{Year: 2026, Month: 12, Day: 23}))
	must(a.Notes.Attach(ctx, n.ID, "pic.png", []byte{0, 1, 2, 255}))
}

func counts(sn *library.Snapshot) string {
	return fmt.Sprint(len(sn.Projects), len(sn.Sections), len(sn.Milestones), len(sn.Tasks), len(sn.Notes), len(sn.Tags), len(sn.Links), len(sn.Attachments))
}

func TestWorkspaceExportImport(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	fill(t, a)
	file := filepath.Join(t.TempDir(), "x", "w.json")
	must(a.Backup.Export(ctx, file))
	if _, err := a.Backup.Export(ctx, file); err == nil {
		t.Error("an existing export was overwritten")
	}
	want := counts(a.snap(t))

	b := openTest(t)
	must(b.Projects.Create(ctx, "Full", "same slug, other project"))
	must(b.Notes.Daily(ctx, domain.Date{Year: 2026, Month: 12, Day: 23}))
	rep := must(b.Backup.Import(ctx, file))
	if rep.Projects != 1 || rep.Tasks != 2 || rep.Notes != 3 || rep.Skipped != 0 {
		t.Errorf("report = %+v", rep)
	}
	sn := b.snap(t)
	if _, found := sn.NoteByTitle("2026-12-23 (imported)"); !found || sn.Projects[0].Slug == sn.Projects[1].Slug {
		t.Error("clashes were not resolved")
	}
	again := must(b.Backup.Import(ctx, file))
	if again.Projects+again.Tasks+again.Notes != 0 || again.Skipped == 0 || counts(b.snap(t)) != counts(sn) {
		t.Errorf("a second import changed something: %+v", again)
	}
	healthy(t, b)

	c := openTest(t)
	data := must(os.ReadFile(file))
	for name, bad := range map[string][]byte{
		"truncated":     data[:len(data)/2],
		"bad timestamp": bytes.Replace(data, []byte(`"created_at": "2`), []byte(`"created_at": "x`), 3),
		"bad status":    bytes.Replace(data, []byte(`"status": "done"`), []byte(`"status": "zzz"`), 1),
		"escape code":   bytes.Replace(data, []byte(`"Root"`), []byte(`"\u001b[2J"`), 1),
		"wrong format":  []byte(`{"terminote_export": 99}`),
	} {
		path := filepath.Join(t.TempDir(), "bad.json")
		ok(t, os.WriteFile(path, bad, 0o600))
		if _, err := c.Backup.Import(ctx, path); err == nil {
			t.Errorf("%s: import succeeded", name)
		}
		if got := counts(c.snap(t)); got != "0 0 0 0 0 0 0 0" {
			t.Errorf("%s: a failed import left data behind: %s", name, got)
		}
	}
	must(c.Backup.Import(ctx, file))
	if got := counts(c.snap(t)); got != want {
		t.Errorf("import into an empty workspace: %s, want %s", got, want)
	}
}

func TestBackupAndRestore(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	fill(t, a)
	want := counts(a.snap(t))
	file := must(a.Backup.Create(ctx, ""))
	if _, err := a.Backup.Create(ctx, file); err == nil {
		t.Error("a backup was overwritten")
	}
	for _, p := range a.snap(t).Tasks {
		_ = a.Tasks.Delete(ctx, p.ID)
	}
	other, err := Open(ctx, a.Config) // a second process with the database open
	ok(t, err)
	defer func() { _ = other.Close() }()
	safety := must(a.Backup.Restore(ctx, file))
	if got := counts(a.snap(t)); got != want {
		t.Errorf("restored = %s, want %s", got, want)
	}
	if got := counts(other.snap(t)); got != want {
		t.Errorf("the other process sees %s, want %s", got, want)
	}
	must(a.Tasks.Create(ctx, task.Draft{Title: "still writable"}))
	healthy(t, a)
	must(a.Backup.Restore(ctx, safety))
	if n := len(a.snap(t).Tasks); n != 0 {
		t.Errorf("the safety copy has %d tasks, want 0", n)
	}

	junk := filepath.Join(t.TempDir(), "junk.db")
	ok(t, os.WriteFile(junk, []byte(strings.Repeat("not a database ", 500)), 0o600))
	before := counts(a.snap(t))
	for _, bad := range []string{junk, filepath.Join(t.TempDir(), "missing.db")} {
		if _, err := a.Backup.Restore(ctx, bad); err == nil {
			t.Errorf("restored %s", bad)
		}
	}
	if counts(a.snap(t)) != before {
		t.Error("a failed restore changed the data")
	}
}

func TestAutomaticBackupsAreDailyAndPruned(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	manual := must(a.Backup.Create(ctx, ""))
	ok(t, a.Backup.Automatic(ctx))
	ok(t, a.Backup.Automatic(ctx))
	if n := len(must(a.Backup.List())); n != 2 {
		t.Fatalf("%d backups, want one manual and one automatic", n)
	}
	for i := range 10 {
		p := filepath.Join(a.Config.Backup.Directory, fmt.Sprintf("auto-%02d.db", i))
		ok(t, os.WriteFile(p, nil, 0o600))
		when := time.Now().Add(-time.Duration(30+i) * time.Hour)
		ok(t, os.Chtimes(p, when, when))
	}
	for _, f := range must(a.Backup.List()) { // make the recent automatic one old
		if strings.HasPrefix(filepath.Base(f.Path), "auto-2") {
			when := time.Now().Add(-25 * time.Hour)
			ok(t, os.Chtimes(f.Path, when, when))
		}
	}
	ok(t, a.Backup.Automatic(ctx))
	if n := len(must(a.Backup.List())); n != a.Config.Backup.Keep+1 {
		t.Errorf("%d backups, want %d automatic and one manual", n, a.Config.Backup.Keep)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Error("a manual backup was deleted")
	}
}

func TestMarkdownRoundTrip(t *testing.T) {
	t.Parallel()
	a, ctx := openTest(t), t.Context()
	fill(t, a)
	sn := a.snap(t)
	slugs := map[string]string{}
	for _, p := range sn.Projects {
		slugs[p.ID] = p.Slug
	}
	dir := filepath.Join(t.TempDir(), "out")
	export := filesystem.Export{Notes: must(a.Notes.ListFull(ctx)), ProjectSlug: slugs, Attachments: sn.Attachments,
		Data: func(id string) ([]byte, error) { _, d, err := a.Notes.AttachmentData(ctx, id); return d, err }}
	if n := must(filesystem.WriteMarkdown(dir, export)); n != 4 {
		t.Errorf("%d files, want 4", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "Daily Notes", "2026", "12", "2026-12-23.md")); err != nil {
		t.Error(err)
	}
	if _, err := filesystem.WriteMarkdown(dir, export); err == nil {
		t.Error("a non-empty directory was accepted")
	}

	b := openTest(t)
	docs := must(filesystem.ReadMarkdown([]string{dir}))
	added, skipped, err := b.Notes.Import(ctx, docs)
	if err != nil || added != 3 || skipped != 0 {
		t.Fatalf("import = %d, %d, %v", added, skipped, err)
	}
	for _, n := range export.Notes {
		got := must(b.Notes.Get(ctx, n.ID))
		if got.Title != n.Title || got.Content != n.Content || !slices.Equal(got.Tags, n.Tags) || (got.DailyDate == nil) != (n.DailyDate == nil) {
			t.Errorf("round trip changed %q: %+v", n.Title, got)
		}
	}
	if added, skipped, _ = b.Notes.Import(ctx, docs); added != 0 || skipped != 3 {
		t.Errorf("second import = %d added, %d skipped", added, skipped)
	}

	foreign := t.TempDir()
	ok(t, os.WriteFile(filepath.Join(foreign, "Plain.md"), []byte("---\naliases: [x]\ntags: [two words]\n---\ntext\x1b[31m\r\n"), 0o600))
	docs = must(filesystem.ReadMarkdown([]string{foreign}))
	if _, _, err := b.Notes.Import(ctx, docs); err != nil {
		t.Fatal(err)
	}
	n, _ := b.snap(t).NoteByTitle("Plain")
	if n = must(b.Notes.Get(ctx, n.ID)); !strings.Contains(n.Content, "aliases: [x]") || strings.Contains(n.Content, "\x1b") || n.Tags[0] != "two-words" {
		t.Errorf("foreign note = %+v", n)
	}
}

func TestUpgradeFromFirstRelease(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	a := must(Open(t.Context(), cfg))
	p := must(a.Projects.Create(t.Context(), "Kept", "words to find"))
	// Rewind to what version 1 of the schema looked like.
	for _, q := range []string{
		"DROP TABLE search_index", "DROP TABLE search_documents", "DROP TABLE attachments", "DROP TABLE recents",
		"ALTER TABLE notes DROP COLUMN revision", "PRAGMA user_version = 1",
	} {
		if strings.HasPrefix(q, "DROP TABLE search_index") {
			rows := must(a.db.Query("SELECT name FROM sqlite_master WHERE type = 'trigger'"))
			var names []string
			for rows.Next() {
				var n string
				ok(t, rows.Scan(&n))
				names = append(names, n)
			}
			ok(t, rows.Close())
			for _, n := range names {
				must(a.db.Exec("DROP TRIGGER " + n))
			}
		}
		if _, err := a.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	ok(t, a.Close())

	a = must(Open(t.Context(), cfg))
	defer func() { _ = a.Close() }()
	if hits := must(a.Search.Search(t.Context(), "words", 5)); len(hits) != 1 || hits[0].ID != p.ID {
		t.Errorf("old data is not searchable: %v", hits)
	}
	if files := must(a.Backup.List()); len(files) != 1 || !strings.Contains(files[0].Path, "before-upgrade-from-v1") {
		t.Errorf("no backup was taken before upgrading: %v", files)
	}
	healthy(t, a)
}
