package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"

	"github.com/bugloper/terminote/migrations"
)

// Snapshot writes a consistent copy of db to path, which must not exist yet.
// VACUUM INTO reads inside a transaction, so changes still in the WAL are
// included and other processes may keep working.
func Snapshot(ctx context.Context, db *sql.DB, path string) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	// Creating the file first claims the name and makes it private.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create backup: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(path)) // our own incomplete file
		}
	}()
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("flush backup: %w", err)
	}
	_, err = Inspect(ctx, path)
	return err
}

// Inspect checks that path is a sound TermiNote database this version can
// read, and returns its schema version. It does not modify the file.
func Inspect(ctx context.Context, path string) (version int, err error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", fileURI(path, "mode=ro&immutable=1"))
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if version, err = schemaVersion(ctx, db); err != nil {
		return 0, fmt.Errorf("not a TermiNote database: %w", err)
	}
	var tables int
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('workspaces', 'projects', 'tasks', 'notes')").Scan(&tables)
	if err != nil || tables != 4 || version < 1 {
		return 0, errors.New("not a TermiNote database")
	}
	ms, err := loadMigrations(migrations.FS)
	if err != nil {
		return 0, err
	}
	if version > len(ms) {
		return 0, &SchemaTooNewError{Database: version, Supported: len(ms)}
	}
	return version, errors.Join(checkIntegrity(ctx, db), checkForeignKeys(ctx, db))
}

// Restore replaces the contents of db with those of the file at path, through
// SQLite's backup API, so that other processes see one atomic change.
func Restore(ctx context.Context, db *sql.DB, path string) error {
	if _, err := Inspect(ctx, path); err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	err = conn.Raw(func(driverConn any) error {
		r, ok := driverConn.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the SQLite driver does not support restoring")
		}
		b, err := r.NewRestore(fileURI(path, "mode=ro"))
		if err != nil {
			return err
		}
		_, err = b.Step(-1) // every page at once
		return errors.Join(err, b.Finish())
	})
	if err := errors.Join(err, conn.Close()); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	return migrate(ctx, db, migrations.FS) // the backup may be older
}

// Check is one result of a health check.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Diagnose runs every database health check.
func Diagnose(ctx context.Context, db *sql.DB) []Check {
	result := func(name, detail string, err error) Check {
		if err != nil {
			return Check{name, false, err.Error()}
		}
		return Check{name, true, detail}
	}
	version, err := schemaVersion(ctx, db)
	checks := []Check{
		result("schema", fmt.Sprintf("version %d", version), err),
		result("integrity", "no corruption found", checkIntegrity(ctx, db)),
		result("references", "all references are valid", checkForeignKeys(ctx, db)),
	}
	_, err = db.ExecContext(ctx, "INSERT INTO search_index (search_index) VALUES ('integrity-check')")
	if err == nil {
		var missing int
		err = db.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM projects) + (SELECT count(*) FROM tasks) + (SELECT count(*) FROM notes) +
			(SELECT count(*) FROM tags) - (SELECT count(*) FROM search_index)`).Scan(&missing)
		if err == nil && missing != 0 {
			err = fmt.Errorf("the index is out of step by %d items", missing)
		}
	}
	return append(checks, result("search index", "complete", err))
}

func checkIntegrity(ctx context.Context, db *sql.DB) error {
	var v string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&v); err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	if v != "ok" {
		return fmt.Errorf("integrity check: %s", v)
	}
	return nil
}

func checkForeignKeys(ctx context.Context, db *sql.DB) (err error) {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if rows.Next() {
		return errors.New("some records refer to records that do not exist")
	}
	return rows.Err()
}

// snapshotBeforeMigration protects an existing database from a faulty upgrade.
func snapshotBeforeMigration(ctx context.Context, db *sql.DB, path string) error {
	ms, err := loadMigrations(migrations.FS)
	if err != nil {
		return err
	}
	v, err := schemaVersion(ctx, db)
	if err != nil || v == 0 || v >= len(ms) {
		return err
	}
	name := fmt.Sprintf("before-upgrade-from-v%d-%s.db", v, time.Now().Format("20060102-150405.000"))
	err = Snapshot(ctx, db, filepath.Join(filepath.Dir(path), "backups", name))
	if errors.Is(err, fs.ErrExist) {
		return nil // another process is taking the same snapshot
	}
	return err
}
