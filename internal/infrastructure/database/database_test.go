package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/migrations"
)

var now = time.Date(2026, 12, 23, 9, 30, 0, 123_000_000, time.UTC)

func openAt(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := Open(t.Context(), path, 5*time.Second)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openTemp(t *testing.T) *sql.DB { return openAt(t, filepath.Join(t.TempDir(), "test.db")) }

func seedWorkspace(t *testing.T, db *sql.DB) workspace.Workspace {
	t.Helper()
	w, err := workspace.New("Test", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewWorkspaceRepository(db).CreateFirst(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	return w
}

func pragma(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var v string
	if err := db.QueryRowContext(t.Context(), "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenAppliesPragmasOnAwkwardPaths(t *testing.T) {
	t.Parallel()
	dir := "Application Support"
	if runtime.GOOS != "windows" {
		dir = "a b?c#d%20e"
	}
	path := filepath.Join(t.TempDir(), dir, "terminote.db")
	db := openAt(t, path)
	for name, want := range map[string]string{
		"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000",
		"user_version": "2", "integrity_check": "ok",
	} {
		if got := pragma(t, db, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("database is not at the requested path: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if info.Size() == 0 {
		t.Error("database file is empty: data went somewhere else")
	}
}

func TestReopenKeepsData(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db := openAt(t, path)
	w := seedWorkspace(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := NewWorkspaceRepository(openAt(t, path)).First(t.Context())
	if err != nil || got != w {
		t.Fatalf("First = %+v, %v; want %+v", got, err, w)
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db := openAt(t, path)
	if _, err := db.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	_, err := Open(t.Context(), path, time.Second)
	var tooNew *SchemaTooNewError
	if !errors.As(err, &tooNew) || tooNew.Database != 99 {
		t.Fatalf("err = %v, want SchemaTooNewError", err)
	}
}

func TestFailedMigrationRollsBackAndCanBeRetried(t *testing.T) {
	t.Parallel()
	db := openTemp(t)
	fsys := fstest.MapFS{}
	files, err := loadMigrations(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range files {
		fsys[m.name] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	next, current := "0003_more.sql", pragma(t, db, "user_version")
	fsys[next] = &fstest.MapFile{Data: []byte("CREATE TABLE extra (id TEXT); INSERT INTO nowhere VALUES (1);")}
	if err := migrate(t.Context(), db, fsys); err == nil {
		t.Fatal("broken migration succeeded")
	}
	if v := pragma(t, db, "user_version"); v != current {
		t.Fatalf("user_version = %s after failure, want %s", v, current)
	}
	fsys[next] = &fstest.MapFile{Data: []byte("CREATE TABLE extra (id TEXT);")} // fails if the table survived
	if err := migrate(t.Context(), db, fsys); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if v := pragma(t, db, "user_version"); v != "3" {
		t.Fatalf("user_version = %s, want 3", v)
	}
}

func TestLoadMigrationsRejectsGaps(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"0001_a.sql": {}, "0003_c.sql": {}}
	if _, err := loadMigrations(fsys); err == nil {
		t.Fatal("a numbering gap was accepted")
	}
}

// Separate handles stand in for separate processes on a brand-new database.
func TestConcurrentFirstRun(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			db, err := Open(context.Background(), path, 20*time.Second)
			if err != nil {
				t.Errorf("Open: %v", err)
				return
			}
			defer func() { _ = db.Close() }()
			w, _ := workspace.New("Test", now)
			if err := NewWorkspaceRepository(db).CreateFirst(context.Background(), w); err != nil {
				t.Errorf("CreateFirst: %v", err)
			}
		})
	}
	wg.Wait()
	var n int
	if err := openAt(t, path).QueryRow("SELECT count(*) FROM workspaces").Scan(&n); err != nil || n != 1 {
		t.Fatalf("workspaces = %d, %v; want exactly 1", n, err)
	}
}

func TestWorkspaceNotFound(t *testing.T) {
	t.Parallel()
	if _, err := NewWorkspaceRepository(openTemp(t)).First(t.Context()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestProjectRoundTripOrderAndSlugClash(t *testing.T) {
	t.Parallel()
	db := openTemp(t)
	w := seedWorkspace(t, db)
	repo := NewProjectRepository(db)

	full, err := project.New(w.ID, "zeta", "Line one\nLine two", now)
	if err != nil {
		t.Fatal(err)
	}
	full.Status, full.ArchivedAt, full.Priority = project.Archived, &now, domain.PriorityUrgent
	full.StartDate, full.DueDate = &domain.Date{Year: 2026, Month: 2, Day: 3}, &domain.Date{Year: 2027, Month: 11, Day: 30}
	plain, _ := project.New(w.ID, "Alpha", "", now)
	for _, p := range []project.Project{full, plain} {
		if err := repo.Create(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.List(t.Context(), w.ID)
	if err != nil || len(got) != 2 {
		t.Fatalf("List = %v, %v", got, err)
	}
	if got[0] != plain {
		t.Errorf("first = %+v, want %+v", got[0], plain)
	}
	z := got[1]
	if *z.StartDate != *full.StartDate || *z.DueDate != *full.DueDate || !z.ArchivedAt.Equal(now) {
		t.Errorf("dates did not round-trip: %+v", z)
	}
	z.StartDate, z.DueDate, z.ArchivedAt = full.StartDate, full.DueDate, full.ArchivedAt
	if z != full {
		t.Errorf("second = %+v, want %+v", z, full)
	}

	dup, _ := project.New(w.ID, "Alpha", "", now)
	if err := repo.Create(t.Context(), dup); !errors.Is(err, project.ErrSlugTaken) {
		t.Errorf("duplicate slug: err = %v, want ErrSlugTaken", err)
	}
	plain.Slug = "free-slug" // so that only the id clashes
	if err := repo.Create(t.Context(), plain); err == nil || errors.Is(err, project.ErrSlugTaken) {
		t.Errorf("duplicate id: err = %v, want a different failure", err)
	}
	orphan, _ := project.New("no-such-workspace", "Orphan", "", now)
	if err := repo.Create(t.Context(), orphan); err == nil {
		t.Error("a project without a workspace was accepted")
	}
}

func TestSchemaDeletionRules(t *testing.T) {
	t.Parallel()
	db := openTemp(t)
	exec := func(q string) error { _, err := db.ExecContext(t.Context(), q); return err }
	must := func(q string) {
		t.Helper()
		if err := exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string) (n int) {
		t.Helper()
		if err := db.QueryRowContext(t.Context(), q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	must(`INSERT INTO workspaces VALUES ('w','W','t','t')`)
	must(`INSERT INTO projects (id,workspace_id,name,slug,color,status,created_at,updated_at) VALUES ('p','w','P','p','blue','active','t','t')`)
	must(`INSERT INTO sections (id,project_id,name,created_at,updated_at) VALUES ('s','p','S','t','t')`)
	must(`INSERT INTO tasks (id,workspace_id,project_id,section_id,title,status,created_at,updated_at) VALUES ('t1','w','p','s','T','todo','t','t')`)
	must(`INSERT INTO tasks (id,workspace_id,parent_id,title,status,created_at,updated_at) VALUES ('t2','w','t1','Sub','todo','t','t')`)
	must(`INSERT INTO notes (id,workspace_id,title,created_at,updated_at) VALUES ('n1','w','A','t','t'),('n2','w','B','t','t')`)
	must(`INSERT INTO note_links VALUES ('n1','B','n2')`)

	if exec(`DELETE FROM projects WHERE id='p'`) == nil {
		t.Error("deleting a project that still has tasks was allowed")
	}
	must(`DELETE FROM sections WHERE id='s'`)
	if count(`SELECT count(*) FROM tasks WHERE id='t1' AND section_id IS NULL AND project_id='p'`) != 1 {
		t.Error("deleting a section must keep its tasks in the project")
	}
	must(`DELETE FROM notes WHERE id='n2'`)
	if count(`SELECT count(*) FROM note_links WHERE target_title='b' AND target_note_id IS NULL`) != 1 {
		t.Error("deleting a linked note must leave an unresolved link")
	}
	if exec(`UPDATE tasks SET status='done' WHERE id='t1'`) == nil {
		t.Error("a done task without completed_at was allowed")
	}
	must(`DELETE FROM tasks WHERE id='t1'`)
	if count(`SELECT count(*) FROM tasks`) != 0 {
		t.Error("subtasks must be deleted with their parent")
	}
}
