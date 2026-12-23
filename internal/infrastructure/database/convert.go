package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// timeLayout has a fixed width, so stored instants sort correctly as text.
const timeLayout = "2006-01-02T15:04:05.000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func formatOptTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatTime(*t)
	return &s
}

func formatOptDate(d *domain.Date) *string {
	if d == nil {
		return nil
	}
	s := d.String()
	return &s
}

// optID maps the domain's "" for "none" to NULL.
func optID(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// reader converts stored text and remembers the first failure, so that a row
// can be converted in one expression.
type reader struct{ err error }

func (r *reader) time(s string) time.Time {
	t, err := time.Parse(timeLayout, s)
	if err != nil && r.err == nil {
		r.err = fmt.Errorf("stored timestamp: %w", err)
	}
	return t
}

func (r *reader) optTime(s *string) *time.Time {
	if s == nil {
		return nil
	}
	t := r.time(*s)
	return &t
}

func (r *reader) optDate(s *string) *domain.Date {
	if s == nil {
		return nil
	}
	d, err := domain.ParseDate(*s)
	if err != nil && r.err == nil {
		r.err = fmt.Errorf("stored date %q: %w", *s, err)
	}
	return &d
}

// convertAll maps rows to domain values, stopping at the first bad row.
func convertAll[R, T any](rows []R, err error, convert func(*reader, R) T) ([]T, error) {
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(rows))
	var r reader
	for _, row := range rows {
		out = append(out, convert(&r, row))
		if r.err != nil {
			return nil, r.err
		}
	}
	return out, nil
}

func convertOne[R, T any](row R, err error, convert func(*reader, R) T) (T, error) {
	var zero T
	if err != nil {
		return zero, notFound(err)
	}
	var r reader
	v := convert(&r, row)
	return v, r.err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

// deleted turns "no rows affected" into ErrNotFound.
func deleted(n int64, err error) error {
	if err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return err
}

func isUnique(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

// inTx runs fn in a transaction. fn must use only the queries it is given: the
// pool has a single connection, so anything else would wait forever.
func inTx(ctx context.Context, db *sql.DB, fn func(*sqlcgen.Queries) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	if err := fn(sqlcgen.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
