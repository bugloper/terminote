// Package tag models labels shared by notes and tasks.
package tag

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/bugloper/terminote/internal/domain"
)

// Tag is a label. Names are unique ignoring ASCII case.
type Tag struct {
	ID        string
	Name      string
	CreatedAt time.Time
}

// Clean validates one tag name; a leading # is optional.
func Clean(name string) (string, error) {
	name, err := domain.CleanLine("tag", strings.TrimLeft(strings.TrimSpace(name), "#"), 50)
	if err != nil {
		return "", err
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '#' }) {
		return "", &domain.ValidationError{Field: "tag", Message: "must not contain spaces, commas or #"}
	}
	return name, nil
}

// ParseList reads names separated by spaces or commas, dropping duplicates.
func ParseList(s string) ([]string, error) {
	return CleanAll(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == ',' }))
}

// CleanAll validates, de-duplicates and sorts names.
func CleanAll(names []string) ([]string, error) {
	var out []string
	for _, n := range names {
		c, err := Clean(n)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, c) }) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out, nil
}

// Has reports whether names contains name, ignoring case.
func Has(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// Repository persists tags. Tags come into being when first used.
type Repository interface {
	List(ctx context.Context, workspaceID string) ([]Tag, error)
	// Rename returns domain.ErrConflict if another tag has the name.
	Rename(ctx context.Context, id, name string) error
	Delete(ctx context.Context, id string) error
}
