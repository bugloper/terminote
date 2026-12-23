// Package app wires configuration, storage and services together.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/bugloper/terminote/internal/application/backup"
	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/application/milestones"
	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/application/projects"
	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/application/tags"
	"github.com/bugloper/terminote/internal/application/tasks"
	"github.com/bugloper/terminote/internal/application/workspaces"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/infrastructure/database"
)

// App holds the running application's dependencies.
type App struct {
	Config    config.Config
	Logger    *slog.Logger
	Workspace workspace.Workspace

	Projects   *projects.Service
	Milestones *milestones.Service
	Tasks      *tasks.Service
	Notes      *notes.Service
	Tags       *tags.Service
	Library    *library.Service
	Search     *search.Service
	Backup     *backup.Service

	db      *sql.DB
	logFile *os.File
}

// Open starts the application: storage, migrations and the first workspace.
// The caller must Close it.
func Open(ctx context.Context, cfg config.Config) (_ *App, err error) {
	a := &App{Config: cfg}
	defer func() {
		if err != nil {
			err = errors.Join(err, a.Close())
		}
	}()

	if a.db, err = database.Open(ctx, cfg.Database.Path, cfg.Database.BusyTimeout); err != nil {
		return nil, err
	}
	// Logs go to a file because the TUI owns the terminal.
	if a.logFile, err = openLog(filepath.Join(filepath.Dir(cfg.Database.Path), "terminote.log")); err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	a.Logger = slog.New(slog.NewTextHandler(a.logFile, nil))

	a.Workspace, err = workspaces.New(database.NewWorkspaceRepository(a.db), time.Now).EnsureDefault(ctx)
	if err != nil {
		return nil, err
	}
	id := a.Workspace.ID
	repos := library.Repositories{
		Projects: database.NewProjectRepository(a.db), Milestones: database.NewMilestoneRepository(a.db),
		Tasks: database.NewTaskRepository(a.db), Notes: database.NewNoteRepository(a.db), Tags: database.NewTagRepository(a.db),
	}
	a.Projects = projects.New(repos.Projects, id, time.Now)
	a.Milestones = milestones.New(repos.Milestones, time.Now)
	a.Tasks = tasks.New(repos.Tasks, id, time.Now)
	a.Notes = notes.New(repos.Notes, id, cfg.DailyNote.Template, time.Now)
	a.Tags = tags.New(repos.Tags, id)
	a.Library = library.New(repos, id)
	a.Search = search.New(database.NewSearchRepository(a.db), time.Now)
	a.Backup = backup.New(database.NewBackupStore(a.db), backup.Options{
		Dir: cfg.Backup.Directory, ExportDir: filepath.Join(filepath.Dir(cfg.Database.Path), "exports"),
		Keep: cfg.Backup.Keep, Automatic: cfg.Backup.Automatic,
	}, time.Now)
	return a, nil
}

// openLog appends to the log, first setting aside one that has grown large.
func openLog(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// Today is the current day in the configured time zone.
func (a *App) Today() domain.Date { return domain.DateOf(time.Now().In(a.Config.Location())) }

// Diagnose checks the health of the database.
func (a *App) Diagnose(ctx context.Context) []database.Check { return database.Diagnose(ctx, a.db) }

// Close releases every resource, reporting all failures.
func (a *App) Close() error {
	var errs []error
	if a.db != nil {
		errs = append(errs, a.db.Close())
	}
	if a.logFile != nil {
		errs = append(errs, a.logFile.Close())
	}
	return errors.Join(errs...)
}
