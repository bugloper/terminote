// Package config loads config.yaml and resolves platform directories.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const appDir = "terminote"

// Accepted values of the settings that are a choice.
var (
	Themes      = []string{"auto", "dark", "light"}
	Views       = []string{"overview", "today", "tasks", "notes", "calendar"}
	WeekStarts  = []string{"monday", "sunday"}
	EditorModes = []string{"edit", "preview", "split"}
)

// Config is the user's settings. An unknown key is an error rather than being
// silently ignored.
type Config struct {
	Theme       string    `yaml:"theme"`        // auto, dark or light
	DefaultView string    `yaml:"default_view"` // one of Views
	Mouse       bool      `yaml:"mouse"`
	Timezone    string    `yaml:"timezone"`   // "local" or an IANA name
	WeekStart   string    `yaml:"week_start"` // monday or sunday
	Editor      Editor    `yaml:"editor"`
	DailyNote   DailyNote `yaml:"daily_note"`
	Backup      Backup    `yaml:"backup"`
	Database    Database  `yaml:"database"`

	path     string
	location *time.Location
}

// Editor configures note editing.
type Editor struct {
	Mode             string        `yaml:"mode"` // edit, preview or split
	Autosave         bool          `yaml:"autosave"`
	AutosaveInterval time.Duration `yaml:"autosave_interval"`
	Vim              bool          `yaml:"vim"`
}

// DailyNote configures journal pages.
type DailyNote struct {
	Template string `yaml:"template"` // may use {{date}} and {{weekday}}
}

// Backup configures backups.
type Backup struct {
	Directory string `yaml:"directory"` // empty means "backups" next to the database
	Automatic bool   `yaml:"automatic"` // once a day, when TermiNote starts
	Keep      int    `yaml:"keep"`      // automatic backups to keep
}

// Database configures storage.
type Database struct {
	Path        string        `yaml:"path"`
	BusyTimeout time.Duration `yaml:"busy_timeout"`
}

// DefaultTemplate is the content of a new daily note.
const DefaultTemplate = `# Daily Notes

## Today's Focus

- [ ]

## Notes

## Meetings

## Ideas

## Completed

## Reflection
`

// Path is the file the settings were read from; it may not exist.
func (c Config) Path() string { return c.path }

// Location is the zone used to display times.
func (c Config) Location() *time.Location { return c.location }

// DefaultPath is where config.yaml lives when --config is not given.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find config directory: %w", err)
	}
	return filepath.Join(dir, appDir, "config.yaml"), nil
}

// Load reads path over the defaults. A missing file means defaults, unless
// required is set because the user named the file explicitly.
func Load(path string, required bool) (Config, error) {
	cfg := Config{
		Theme: "auto", DefaultView: "overview", Mouse: true, Timezone: "local", WeekStart: "monday",
		Editor:    Editor{Mode: "edit", Autosave: true, AutosaveInterval: 700 * time.Millisecond},
		DailyNote: DailyNote{Template: DefaultTemplate},
		Backup:    Backup{Automatic: true, Keep: 7},
		Database:  Database{BusyTimeout: 5 * time.Second},
		path:      path,
	}
	body, err := os.ReadFile(path)
	if err != nil && (required || !errors.Is(err, fs.ErrNotExist)) {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(body))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.resolve(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func (c *Config) resolve() error {
	for _, f := range []struct {
		key, value string
		allowed    []string
	}{
		{"theme", c.Theme, Themes},
		{"default_view", c.DefaultView, Views},
		{"week_start", c.WeekStart, WeekStarts},
		{"editor.mode", c.Editor.Mode, EditorModes},
	} {
		if !slices.Contains(f.allowed, f.value) {
			return fmt.Errorf("%s: %q is not one of %s", f.key, f.value, strings.Join(f.allowed, ", "))
		}
	}
	if c.Database.BusyTimeout <= 0 {
		return errors.New("database.busy_timeout: must be positive, for example 5s")
	}
	if c.Editor.AutosaveInterval < 100*time.Millisecond || c.Editor.AutosaveInterval > time.Minute {
		return errors.New("editor.autosave_interval: must be between 100ms and 1m")
	}
	if c.Backup.Keep < 1 {
		return errors.New("backup.keep: must be at least 1")
	}
	c.location = time.Local
	if c.Timezone != "local" {
		loc, err := time.LoadLocation(c.Timezone)
		if err != nil || c.Timezone == "" {
			return fmt.Errorf("timezone: %q is not \"local\" or an IANA name such as Asia/Tokyo", c.Timezone)
		}
		c.location = loc
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}
	if c.Database.Path == "" {
		c.Database.Path = filepath.Join(dataDir(runtime.GOOS, home, os.Getenv), "terminote.db")
	}
	if c.Database.Path, err = absolute("database.path", c.Database.Path, home); err != nil {
		return err
	}
	if c.Backup.Directory == "" {
		c.Backup.Directory = filepath.Join(filepath.Dir(c.Database.Path), "backups")
	}
	c.Backup.Directory, err = absolute("backup.directory", c.Backup.Directory, home)
	return err
}

func absolute(key, path, home string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest), nil
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s: %q must be absolute or start with ~/", key, path)
	}
	return path, nil
}

// dataDir is the platform's application data directory for TermiNote.
func dataDir(goos, home string, getenv func(string) string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", appDir)
	case "windows":
		if dir := getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, appDir)
		}
		return filepath.Join(home, "AppData", "Local", appDir)
	default:
		// The XDG specification says to ignore relative values.
		if dir := getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
			return filepath.Join(dir, appDir)
		}
		return filepath.Join(home, ".local", "share", appDir)
	}
}
