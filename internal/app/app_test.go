package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/bugloper/terminote/internal/config"
)

// testConfig goes through a real config file, so that every path derived from
// the database path lands in the temporary directory too.
func testConfig(t testing.TB) config.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := fmt.Sprintf("database:\n  path: '%s'\n  busy_timeout: 10s\n", filepath.Join(dir, "t.db"))
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Backup.Directory, dir) {
		t.Fatalf("test would write backups to %s", cfg.Backup.Directory)
	}
	return cfg
}

func TestOpenIsRepeatable(t *testing.T) {
	t.Parallel()
	cfg := testConfig(t)
	var ids []string
	for range 2 {
		a, err := Open(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, a.Workspace.ID)
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if ids[0] != ids[1] {
		t.Errorf("workspace was recreated: %v", ids)
	}
}

func TestConcurrentCreatesGetDistinctSlugs(t *testing.T) {
	t.Parallel()
	a, err := Open(t.Context(), testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := a.Projects.Create(context.Background(), "Same", ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	ps, err := a.Projects.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range ps {
		seen[p.Slug] = true
	}
	for _, want := range []string{"same", "same-2", "same-3", "same-4", "same-5"} {
		if !seen[want] {
			t.Errorf("missing slug %s in %v", want, seen)
		}
	}
}
