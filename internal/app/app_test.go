package app

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bugloper/terminote/internal/config"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "none.yaml"), false)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = config.Database{Path: filepath.Join(t.TempDir(), "t.db"), BusyTimeout: 10 * time.Second}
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
