// Package domain holds the vocabulary shared by every entity: identifiers,
// priorities, calendar dates and typed errors.
package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrNotFound reports that a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// ValidationError reports a value the user can correct.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + " " + e.Message }

// NewID returns a time-ordered UUIDv7.
func NewID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return id.String(), nil
}

// CleanLine validates a required single-line label such as a name or title.
// Control characters are rejected because they would corrupt the terminal.
func CleanLine(field, value string, maxRunes int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", &ValidationError{field, "is required"}
	}
	if err := checkText(field, value, maxRunes, false); err != nil {
		return "", err
	}
	return value, nil
}

// CleanText validates optional multi-line text.
func CleanText(field, value string, maxRunes int) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	if err := checkText(field, value, maxRunes, true); err != nil {
		return "", err
	}
	return value, nil
}

func checkText(field, value string, maxRunes int, multiline bool) error {
	if !utf8.ValidString(value) {
		return &ValidationError{field, "must be valid UTF-8"}
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return &ValidationError{field, fmt.Sprintf("must be at most %d characters", maxRunes)}
	}
	for _, r := range value {
		if multiline && (r == '\n' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return &ValidationError{field, "must not contain control characters"}
		}
	}
	return nil
}

// Priority ranks projects and tasks; higher is more pressing.
type Priority int

const (
	PriorityNone Priority = iota
	PriorityLow
	PriorityMedium
	PriorityHigh
	PriorityUrgent
)

func (p Priority) String() string {
	switch p {
	case PriorityLow:
		return "Low"
	case PriorityMedium:
		return "Medium"
	case PriorityHigh:
		return "High"
	case PriorityUrgent:
		return "Urgent"
	default:
		return "None"
	}
}

// Date is a calendar day with no time zone, as used for start and due dates.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseDate reads a YYYY-MM-DD date.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, &ValidationError{"date", "must be a valid YYYY-MM-DD date"}
	}
	y, m, d := t.Date()
	return Date{y, m, d}, nil
}

func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day) }
