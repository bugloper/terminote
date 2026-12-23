// Package backup coordinates backups, restores and workspace transfer.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	manualPrefix = "terminote-"
	autoPrefix   = "auto-"
	stamp        = "20060102-150405.000"
	autoEvery    = 24 * time.Hour
)

// Report counts what an import did.
type Report struct{ Projects, Tasks, Notes, Skipped int }

// Store is the database side of backups.
type Store interface {
	// Snapshot writes a consistent copy to a path that does not exist yet.
	Snapshot(ctx context.Context, path string) error
	// Restore replaces everything with a verified backup.
	Restore(ctx context.Context, path string) error
	Export(ctx context.Context, w io.Writer) error
	Import(ctx context.Context, r io.Reader) (Report, error)
}

// Options configure a Service.
type Options struct {
	Dir       string // where backups go
	ExportDir string // where exports made from the interface go
	Keep      int    // automatic backups to keep
	Automatic bool
}

// Service exposes backup operations.
type Service struct {
	store Store
	opts  Options
	now   func() time.Time
}

// New returns a Service. now supplies the current time.
func New(store Store, opts Options, now func() time.Time) *Service { return &Service{store, opts, now} }

// File is an existing backup.
type File struct {
	Path string    `json:"path"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

// Create makes a backup and returns its path. An empty path means a new file
// in the backup directory. Existing files are never overwritten.
func (s *Service) Create(ctx context.Context, path string) (string, error) {
	if path == "" {
		path = filepath.Join(s.opts.Dir, manualPrefix+s.now().Format(stamp)+".db")
	}
	return path, s.store.Snapshot(ctx, path)
}

// Automatic makes a daily backup if one is due, then deletes the oldest
// automatic ones beyond the limit. Backups made by hand are never deleted.
func (s *Service) Automatic(ctx context.Context) error {
	if !s.opts.Automatic {
		return nil
	}
	files, err := s.List()
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(f File) bool { return !strings.HasPrefix(filepath.Base(f.Path), autoPrefix) })
	if len(files) > 0 && s.now().Sub(files[0].Time) < autoEvery {
		return nil
	}
	if err := s.store.Snapshot(ctx, filepath.Join(s.opts.Dir, autoPrefix+s.now().Format(stamp)+".db")); err != nil {
		return err
	}
	var errs []error
	for i, f := range files {
		if i+1 >= s.opts.Keep { // the new backup takes one place
			errs = append(errs, os.Remove(f.Path))
		}
	}
	return errors.Join(errs...)
}

// List returns the files in the backup directory, latest first.
func (s *Service) List() ([]File, error) {
	entries, err := os.ReadDir(s.opts.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	var out []File
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || filepath.Ext(e.Name()) != ".db" {
			continue
		}
		out = append(out, File{filepath.Join(s.opts.Dir, e.Name()), info.Size(), info.ModTime()})
	}
	slices.SortFunc(out, func(a, b File) int { return b.Time.Compare(a.Time) })
	return out, nil
}

// Restore replaces all data with a backup. The current data is backed up
// first, and the path of that safety copy is returned.
func (s *Service) Restore(ctx context.Context, path string) (safety string, err error) {
	safety = filepath.Join(s.opts.Dir, "before-restore-"+s.now().Format(stamp)+".db")
	if err := s.store.Snapshot(ctx, safety); err != nil {
		return "", fmt.Errorf("protect current data: %w", err)
	}
	return safety, s.store.Restore(ctx, path)
}

// Export writes the workspace as JSON to a new file. An empty path means a new
// file in the export directory.
func (s *Service) Export(ctx context.Context, path string) (_ string, err error) {
	if path == "" {
		path = filepath.Join(s.opts.ExportDir, "workspace-"+s.now().Format(stamp)+".json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("create export: %w", err)
	}
	if err := errors.Join(s.store.Export(ctx, f), f.Sync(), f.Close()); err != nil {
		return "", errors.Join(err, os.Remove(path)) // our own incomplete file
	}
	return path, nil
}

// Import adds an exported workspace to this one: everything, or nothing.
func (s *Service) Import(ctx context.Context, path string) (rep Report, err error) {
	f, err := os.Open(path)
	if err != nil {
		return rep, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return s.store.Import(ctx, f)
}
