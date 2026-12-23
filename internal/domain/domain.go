// Package domain holds the vocabulary shared by every entity: identifiers,
// priorities, calendar dates and typed errors.
package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrNotFound reports that a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict reports that stored data changed since it was read.
var ErrConflict = errors.New("changed elsewhere")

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

// ParseID checks that s is a UUID in its usual form.
func ParseID(s string) (string, error) {
	id, err := uuid.Parse(s)
	if err != nil || id.String() != s {
		return "", &ValidationError{"id", "is not a valid identifier"}
	}
	return s, nil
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

// ParsePriority reads a priority name.
func ParsePriority(s string) (Priority, error) {
	for p := PriorityNone; p <= PriorityUrgent; p++ {
		if strings.EqualFold(s, p.String()) {
			return p, nil
		}
	}
	return 0, &ValidationError{"priority", "must be none, low, medium, high or urgent"}
}
