package database

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// SchemaTooNewError means the database was written by a newer TermiNote.
type SchemaTooNewError struct{ Database, Supported int }

func (e *SchemaTooNewError) Error() string {
	return fmt.Sprintf("database schema is version %d but this TermiNote supports up to %d; please upgrade TermiNote",
		e.Database, e.Supported)
}

type migration struct {
	name string
	sql  string
}

// loadMigrations reads migrations in order and insists on 0001, 0002, ... so a
// misnumbered file fails loudly instead of being skipped.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	names, err := fs.Glob(fsys, "*.sql") // sorted
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	out := make([]migration, 0, len(names))
	for i, name := range names {
		prefix, _, _ := strings.Cut(name, "_")
		if n, err := strconv.Atoi(prefix); err != nil || n != i+1 {
			return nil, fmt.Errorf("migration %s: expected number %04d", name, i+1)
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		out = append(out, migration{name, string(body)})
	}
	return out, nil
}

// migrate applies pending migrations, each in its own transaction. The applied
// version lives in PRAGMA user_version, which commits or rolls back together
// with the schema change it describes.
func migrate(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	ms, err := loadMigrations(fsys)
	if err != nil {
		return err
	}
	current, err := schemaVersion(ctx, db)
	if err != nil {
		return err
	}
	if current > len(ms) {
		return &SchemaTooNewError{Database: current, Supported: len(ms)}
	}
	for v := current + 1; v <= len(ms); v++ {
		if err := apply(ctx, db, v, ms[v-1]); err != nil {
			return fmt.Errorf("migration %s: %w", ms[v-1].name, err)
		}
	}
	return nil
}

func apply(ctx context.Context, db *sql.DB, version int, m migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	// Re-check under the write lock: another process may have just migrated.
	current, err := schemaVersion(ctx, tx)
	if err != nil {
		return err
	}
	if current >= version {
		return nil
	}
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return err
	}
	// PRAGMA does not accept bound parameters; version is our own integer.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}

func schemaVersion(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (int, error) {
	var v int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}
