// Package search offers full-text search, fuzzy matching and recent items.
package search

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Markers around matched text in a Hit.
const (
	MatchStart = "\x02"
	MatchEnd   = "\x03"
)

// Kinds of recent item.
const (
	RecentSearch  = "search"
	RecentCommand = "command"
)

// Hit is one search result.
type Hit struct {
	Kind    string // project, task, note or tag
	ID      string
	Title   string // with match markers
	Snippet string // with match markers
}

// Index is the full-text store.
type Index interface {
	Search(ctx context.Context, text string, limit int) ([]Hit, error)
	Touch(ctx context.Context, kind, value string, now time.Time) error
	Recent(ctx context.Context, kind string) ([]string, error)
}

// Service exposes search operations.
type Service struct {
	index Index
	now   func() time.Time
}

// New returns a Service. now supplies the current time.
func New(index Index, now func() time.Time) *Service { return &Service{index, now} }

// Search returns the best matches. Every word must match, as a prefix.
func (s *Service) Search(ctx context.Context, text string, limit int) ([]Hit, error) {
	hits, err := s.index.Search(ctx, text, limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return hits, nil
}

// Remember records a used search or command.
func (s *Service) Remember(ctx context.Context, kind, value string) error {
	if value = strings.TrimSpace(value); value == "" {
		return nil
	}
	return s.index.Touch(ctx, kind, value, s.now())
}

// Recent lists used searches or commands, latest first.
func (s *Service) Recent(ctx context.Context, kind string) ([]string, error) {
	return s.index.Recent(ctx, kind)
}

// Plain removes match markers.
func Plain(s string) string { return strings.NewReplacer(MatchStart, "", MatchEnd, "").Replace(s) }
