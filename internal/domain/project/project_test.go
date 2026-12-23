package project

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bugloper/terminote/internal/domain"
)

func TestSlugify(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Aurora":            "aurora",
		"  Web -- Site 2! ": "web-site-2",
		"Sam's Notes":       "sams-notes",
		"Été":               "été",
		"हिन्दी नोट":        "हिन्दी-नोट",
		"🚀":                 "project",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewValidates(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ name, desc string }{
		"blank":           {"  ", ""},
		"escape sequence": {"\x1b[31mred", ""},
		"newline":         {"a\nb", ""},
		"too long":        {strings.Repeat("é", maxName+1), ""},
		"bad utf-8":       {"\xff", ""},
		"bad description": {"ok", "bell\a"},
	} {
		var invalid *domain.ValidationError
		if _, err := New("w", tc.name, tc.desc, time.Now()); !errors.As(err, &invalid) {
			t.Errorf("%s: err = %v, want ValidationError", name, err)
		}
	}
	p, err := New("w", " "+strings.Repeat("é", maxName)+" ", "one\r\ntwo", time.Now())
	if err != nil || p.Status != Planning || p.Description != "one\ntwo" || p.CreatedAt.Location() != time.UTC {
		t.Errorf("New = %+v, %v", p, err)
	}
}
