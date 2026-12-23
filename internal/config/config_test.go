package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, body string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path, true)
}

func TestDefaultsWhenFileIsMissingOrEmpty(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "none.yaml")
	a, err := Load(missing, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := load(t, "# only a comment\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Config{a, b} {
		if c.Theme != "auto" || c.DefaultView != "overview" || !c.Mouse || c.Location() != time.Local ||
			c.Database.BusyTimeout != 5*time.Second || filepath.Base(c.Database.Path) != "terminote.db" {
			t.Errorf("unexpected defaults: %+v", c)
		}
	}
	if _, err := Load(missing, true); err == nil {
		t.Error("an explicitly named missing file must be an error")
	}
}

func TestOverrides(t *testing.T) {
	t.Parallel()
	c, err := load(t, "theme: light\nmouse: false\ntimezone: Asia/Tokyo\ndatabase:\n  path: ~/x/y.db\n")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if c.Theme != "light" || c.Mouse || c.Location().String() != "Asia/Tokyo" ||
		c.Database.Path != filepath.Join(home, "x", "y.db") || c.Database.BusyTimeout != 5*time.Second {
		t.Errorf("unexpected config: %+v", c)
	}
}

func TestInvalidSettingsNameTheKey(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"theme: neon":                   "theme",
		"default_view: inbox":           "default_view",
		"timezone: Mars/Base":           "timezone",
		"timezone: ''":                  "timezone",
		"database: {busy_timeout: 0s}":  "busy_timeout",
		"database: {path: relative.db}": "database.path",
		"thme: dark":                    "thme",
	} {
		if _, err := load(t, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want mention of %q", body, err, want)
		}
	}
}

func TestDataDir(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, tc := range []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"darwin", nil, filepath.Join("h", "Library", "Application Support", "terminote")},
		{"linux", nil, filepath.Join("h", ".local", "share", "terminote")},
		{"linux", map[string]string{"XDG_DATA_HOME": "relative"}, filepath.Join("h", ".local", "share", "terminote")},
		{"windows", map[string]string{"LOCALAPPDATA": "L"}, filepath.Join("L", "terminote")},
	} {
		if got := dataDir(tc.goos, "h", env(tc.env)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.goos, got, tc.want)
		}
	}
}

func TestSetKeepsCommentsAndRejectsBadValues(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	if _, err := Set(path, "theme", "light"); err != nil { // no file yet
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# mine\ntheme: light # bright\neditor:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Set(path, "editor.vim", "true"); err != nil {
		t.Fatal(err)
	}
	c, err := Set(path, "theme", "dark")
	if err != nil || c.Theme != "dark" || !c.Editor.Vim || c.Path() != path {
		t.Fatalf("config = %+v, %v", c, err)
	}
	before, _ := os.ReadFile(path)
	if s := string(before); !strings.Contains(s, "# mine") || !strings.Contains(s, "# bright") {
		t.Errorf("comments were lost:\n%s", s)
	}
	if _, err := Set(path, "theme", "neon"); err == nil {
		t.Error("an invalid value was accepted")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Error("a rejected change altered the file")
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("temporary files were left behind: %v", files)
	}
}
