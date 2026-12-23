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

	"github.com/bugloper/terminote/internal/application/projects"
	"github.com/bugloper/terminote/internal/application/workspaces"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain/workspace"
	"github.com/bugloper/terminote/internal/infrastructure/database"
)

// App holds the running application's dependencies.
type App struct {
	Config    config.Config
	Logger    *slog.Logger
	Workspace workspace.Workspace
	Projects  *projects.Service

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
	logPath := filepath.Join(filepath.Dir(cfg.Database.Path), "terminote.log")
	if a.logFile, err = os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	a.Logger = slog.New(slog.NewTextHandler(a.logFile, nil))

	a.Workspace, err = workspaces.New(database.NewWorkspaceRepository(a.db), time.Now).EnsureDefault(ctx)
	if err != nil {
		return nil, err
	}
	a.Projects = projects.New(database.NewProjectRepository(a.db), a.Workspace.ID, time.Now)
	return a, nil
}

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
