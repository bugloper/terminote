package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/bugloper/terminote/internal/application/search"
	"github.com/bugloper/terminote/internal/infrastructure/database/sqlcgen"
)

// SearchRepository runs full-text queries and remembers recent ones.
type SearchRepository struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

// NewSearchRepository returns a repository backed by db.
func NewSearchRepository(db *sql.DB) *SearchRepository {
	return &SearchRepository{db, sqlcgen.New(db)}
}

var _ search.Index = (*SearchRepository)(nil)

// searchSQL is written by hand because sqlc cannot parse FTS5's auxiliary
// functions. A match in the title counts eight times as much as in the body.
const searchSQL = `
SELECT d.kind, d.entity_id, highlight(search_index, 0, char(2), char(3)),
       snippet(search_index, 1, char(2), char(3), '…', 24)
FROM search_index JOIN search_documents d ON d.id = search_index.rowid
WHERE search_index MATCH ? ORDER BY bm25(search_index, 8.0, 1.0) LIMIT ?`

// Search returns the best matches for the words in text; every word must
// match, and each may be a prefix.
func (r *SearchRepository) Search(ctx context.Context, text string, limit int) (_ []search.Hit, err error) {
	query := matchQuery(text)
	if query == "" {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, searchSQL, query, limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var out []search.Hit
	for rows.Next() {
		var h search.Hit
		if err := rows.Scan(&h.Kind, &h.ID, &h.Title, &h.Snippet); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// matchQuery quotes each word, so nothing the user types is read as FTS syntax.
func matchQuery(text string) string {
	var terms []string
	for _, w := range strings.Fields(strings.ReplaceAll(text, "\x00", " ")) {
		if strings.ContainsFunc(w, isTokenRune) {
			terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
		}
	}
	return strings.Join(terms, " ")
}

// Touch records value as the most recently used of its kind.
func (r *SearchRepository) Touch(ctx context.Context, kind, value string, now time.Time) error {
	return inTx(ctx, r.db, func(q *sqlcgen.Queries) error {
		if err := q.TouchRecent(ctx, sqlcgen.TouchRecentParams{Kind: kind, Value: value, UsedAt: formatTime(now)}); err != nil {
			return err
		}
		return q.TrimRecents(ctx, kind)
	})
}

// Recent lists values of a kind, latest first.
func (r *SearchRepository) Recent(ctx context.Context, kind string) ([]string, error) {
	return r.q.ListRecents(ctx, kind)
}

func isTokenRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
