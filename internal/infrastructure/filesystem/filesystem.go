// Package filesystem exports notes to, and imports them from, Markdown files.
package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/infrastructure/markdown"
)

// maxImport guards against importing something that is not really a note.
const maxImport = 10 << 20

// Export is what WriteMarkdown writes.
type Export struct {
	Notes       []note.Note       // with content
	ProjectSlug map[string]string // by project id
	Attachments []note.Attachment
	Data        func(id string) ([]byte, error)
}

// WriteMarkdown writes every note as a .md file below dir, which must be empty
// or not exist yet, so nothing can be overwritten.
func WriteMarkdown(dir string, e Export) (files int, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	if len(entries) > 0 {
		return 0, fmt.Errorf("%s is not empty; choose a new directory", dir)
	}
	used := map[string]bool{}
	write := func(folder, name, ext string, data []byte) error {
		name = safeName(name)
		path := filepath.Join(folder, name+ext)
		for n := 2; used[strings.ToLower(path)]; n++ {
			path = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", name, n, ext))
		}
		used[strings.ToLower(path)] = true
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		files++
		return errors.Join(err, f.Close())
	}
	for _, n := range e.Notes {
		folder := "Notes"
		if slug := e.ProjectSlug[n.ProjectID]; slug != "" {
			folder = filepath.Join("Projects", safeName(slug))
		}
		if d := n.DailyDate; d != nil {
			folder = filepath.Join("Daily Notes", fmt.Sprintf("%04d", d.Year), fmt.Sprintf("%02d", d.Month))
		}
		doc, err := markdown.Join(markdown.Meta{ID: n.ID, Title: n.Title, Project: e.ProjectSlug[n.ProjectID], Tags: n.Tags,
			Created: n.CreatedAt.Format(time.RFC3339), Updated: n.UpdatedAt.Format(time.RFC3339)}, n.Content)
		if err != nil {
			return files, err
		}
		if err := write(folder, n.Title, ".md", []byte(doc)); err != nil {
			return files, err
		}
	}
	for _, a := range e.Attachments {
		data, err := e.Data(a.ID)
		if err != nil {
			return files, err
		}
		ext := filepath.Ext(a.Name)
		if err := write(filepath.Join("Attachments", a.NoteID), strings.TrimSuffix(a.Name, ext), safeName(ext), data); err != nil {
			return files, err
		}
	}
	return files, nil
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)

// safeName makes s usable as a file name on every platform.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, s)
	for len(s) > 180 { // most file systems allow 255 bytes
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	s = strings.TrimRight(s, ". ")
	if s == "" || strings.Trim(s, ".") == "" || reserved.MatchString(s) {
		return "_" + s
	}
	return s
}

// ReadMarkdown reads .md files; a directory is searched recursively. Symbolic
// links inside directories are not followed.
func ReadMarkdown(paths []string) ([]notes.Imported, error) {
	var out []notes.Imported
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path != root && d.IsDir() && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir // .git, .obsidian and the like
			}
			if d.IsDir() || path != root && (!d.Type().IsRegular() || !isMarkdown(path)) {
				return nil
			}
			doc, err := readOne(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			out = append(out, doc)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isMarkdown(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

func readOne(path string) (notes.Imported, error) {
	info, err := os.Stat(path)
	if err != nil {
		return notes.Imported{}, err
	}
	if info.Size() > maxImport {
		return notes.Imported{}, fmt.Errorf("larger than %d MB", maxImport>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return notes.Imported{}, err
	}
	if !utf8.Valid(data) {
		return notes.Imported{}, errors.New("not UTF-8 text")
	}
	meta, body := markdown.Split(string(data))
	doc := notes.Imported{Title: meta.Title, Content: body, Tags: meta.Tags}
	if _, err := domain.ParseID(meta.ID); err == nil {
		doc.ID = meta.ID
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if d, err := domain.ParseDate(name); err == nil {
		doc.DailyDate = &d
	}
	if doc.Title == "" {
		doc.Title = name // links between files refer to the file name
	}
	return doc, nil
}
