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

// Views that default_view may name.
var Views = []string{"overview", "today", "tasks", "notes", "calendar"}

// Config is the user's settings. Only settings that take effect are listed;
// an unknown key is an error rather than being silently ignored.
type Config struct {
	Theme       string   `yaml:"theme"`        // auto, dark or light
	DefaultView string   `yaml:"default_view"` // one of Views
	Mouse       bool     `yaml:"mouse"`
	Timezone    string   `yaml:"timezone"` // "local" or an IANA name
	Database    Database `yaml:"database"`

	location *time.Location
}

// Database configures storage.
type Database struct {
	Path        string        `yaml:"path"`
	BusyTimeout time.Duration `yaml:"busy_timeout"`
}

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
		Theme: "auto", DefaultView: "overview", Mouse: true, Timezone: "local",
		Database: Database{BusyTimeout: 5 * time.Second},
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
	if themes := []string{"auto", "dark", "light"}; !slices.Contains(themes, c.Theme) {
		return fmt.Errorf("theme: %q is not one of %s", c.Theme, strings.Join(themes, ", "))
	}
	if !slices.Contains(Views, c.DefaultView) {
		return fmt.Errorf("default_view: %q is not one of %s", c.DefaultView, strings.Join(Views, ", "))
	}
	if c.Database.BusyTimeout <= 0 {
		return errors.New("database.busy_timeout: must be positive, for example 5s")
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
	switch rest, ok := strings.CutPrefix(c.Database.Path, "~/"); {
	case c.Database.Path == "":
		c.Database.Path = filepath.Join(dataDir(runtime.GOOS, home, os.Getenv), "terminote.db")
	case ok:
		c.Database.Path = filepath.Join(home, rest)
	case !filepath.IsAbs(c.Database.Path):
		return fmt.Errorf("database.path: %q must be absolute or start with ~/", c.Database.Path)
	}
	return nil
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
