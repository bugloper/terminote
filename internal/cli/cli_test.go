package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sandbox struct {
	t      *testing.T
	config string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := fmt.Sprintf("database:\n  path: '%s'\nbackup:\n  directory: '%s'\n", filepath.Join(dir, "t.db"), filepath.Join(dir, "backups"))
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return sandbox{t, path}
}

func (s sandbox) run(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := New("test")
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"--config", s.config}, args...))
	err := cmd.ExecuteContext(s.t.Context())
	return out.String(), err
}

func (s sandbox) must(args ...string) string {
	s.t.Helper()
	out, err := s.run(args...)
	if err != nil {
		s.t.Fatalf("%v: %v", args, err)
	}
	return out
}

func TestProjectCommands(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	if out := s.must("project", "list", "--json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty list = %q, want []", out)
	}
	if out := s.must("project", "create", "Aurora"); out != "Created Aurora (aurora)\n" {
		t.Errorf("create = %q", out)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(s.must("project", "create", "Aurora", "-d", "Second", "--json")), &created); err != nil {
		t.Fatal(err)
	}
	if created["slug"] != "aurora-2" || created["description"] != "Second" || created["status"] != "planning" || created["due_date"] != nil {
		t.Errorf("created = %v", created)
	}
	if out := s.must("project", "list"); strings.Count(out, "Aurora") != 2 || !strings.Contains(out, "SLUG") {
		t.Errorf("list = %q", out)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	for _, args := range [][]string{
		{"project", "create"}, {"project", "create", " "}, {"project", "create", "\x1b[2J"},
		{"nonsense"}, {"project", "nonsense"},
	} {
		if _, err := s.run(args...); err == nil {
			t.Errorf("%q succeeded", args)
		}
	}
	missing := sandbox{t, filepath.Join(t.TempDir(), "none.yaml")}
	if _, err := missing.run("project", "list"); err == nil {
		t.Error("a missing --config file was accepted")
	}
}

func TestShellCompletion(t *testing.T) {
	t.Parallel()
	s := newSandbox(t)
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if out := s.must("completion", shell); !strings.Contains(out, "terminote") {
			t.Errorf("%s completion is empty", shell)
		}
	}
}
