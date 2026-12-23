// Package database implements persistence on SQLite.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite" // also registers the "sqlite" driver
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/bugloper/terminote/migrations"
)

// Open opens (creating if needed) the database at path and migrates it to the
// current schema. The caller must Close the returned handle.
func Open(ctx context.Context, path string, busyTimeout time.Duration) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	// Notes are private, so neither the directory nor the file is readable by
	// other users. SQLite gives its -wal and -shm files the same mode.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open database file: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("open database file: %w", err)
	}

	db, err := sql.Open("sqlite", dsn(path, busyTimeout))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// One connection serialises this process's access. Queries here take
	// microseconds, and it rules out SQLITE_BUSY between our own goroutines;
	// WAL and the busy timeout handle other processes.
	db.SetMaxOpenConns(1)
	err = retryBusy(ctx, busyTimeout, func() error {
		if err := snapshotBeforeMigration(ctx, db, path); err != nil {
			return err
		}
		return migrate(ctx, db, migrations.FS)
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// retryBusy repeats fn while the database is locked. SQLite does not apply its
// busy timeout while switching a new database to WAL, so two processes
// starting together need this.
func retryBusy(ctx context.Context, timeout time.Duration, fn func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := fn()
		var e *sqlite.Error
		if !errors.As(err, &e) || e.Code()&0xff != sqlite3.SQLITE_BUSY || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func dsn(path string, busyTimeout time.Duration) string {
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	// Take the write lock at BEGIN, so a transaction cannot fail half way
	// through when it upgrades from reading to writing.
	q.Set("_txlock", "immediate")
	return fileURI(path, q.Encode())
}

// fileURI escapes path: "Application Support" contains a space, and '?', '#'
// or '%' would otherwise change its meaning.
func fileURI(path, query string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // Windows drive letters: file:///C:/...
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: query}).String()
}
