// Package note models Markdown notes and the links between them.
package note

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/tag"
)

// MaxAttachment is the largest file that can be attached.
const MaxAttachment = 25 << 20

// Note is a Markdown document. Lists leave Content empty.
type Note struct {
	ID          string
	WorkspaceID string
	ProjectID   string
	Title       string
	Content     string
	DailyDate   *domain.Date // set only on daily notes
	Tags        []string
	Revision    int // increases whenever Content changes
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

// New builds a valid note.
func New(workspaceID, projectID, title, content string, tags []string, now time.Time) (Note, error) {
	id, err := domain.NewID()
	if err != nil {
		return Note{}, err
	}
	n := Note{
		ID: id, WorkspaceID: workspaceID, ProjectID: projectID, Title: title, Content: CleanContent(content),
		Tags: tags, Revision: 1, CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	return n, n.Validate()
}

// Validate cleans the title and tags and checks them.
func (n *Note) Validate() (err error) {
	if n.Title, err = domain.CleanLine("title", n.Title, 200); err != nil {
		return err
	}
	if strings.ContainsAny(n.Title, "[]|#") {
		return &domain.ValidationError{Field: "title", Message: "must not contain [ ] | or #, which have a meaning in links"}
	}
	n.Tags, err = tag.CleanAll(n.Tags)
	return err
}

// CleanContent makes text safe to store and display: line endings become \n,
// invalid UTF-8 is replaced, and control characters other than tabs are dropped.
func CleanContent(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// CleanTitle turns arbitrary text, such as a file name, into a valid title.
func CleanTitle(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("[]|#", r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > 200 {
		s = strings.TrimSpace(string(r[:200]))
	}
	if s == "" {
		return "Untitled"
	}
	return s
}

// Link connects a note to a title. TargetID is empty while unresolved.
type Link struct{ SourceID, TargetTitle, TargetID string }

// Attachment describes a file stored with a note.
type Attachment struct {
	ID        string
	NoteID    string
	Name      string
	Size      int
	CreatedAt time.Time
}

// A target may carry a #heading or an |alias, which are not part of the title.
var linkPattern = regexp.MustCompile(`\[\[([^\[\]|#\n]+)([#|][^\[\]\n]*)?\]\]`)

// LinkTitles returns the distinct titles linked from content, in order. Links
// inside code are ignored.
func LinkTitles(content string) []string {
	var out []string
	seen := map[string]bool{}
	eachProse(content, func(s string) string {
		for _, m := range linkPattern.FindAllStringSubmatch(s, -1) {
			title := strings.TrimSpace(m[1])
			if key := strings.ToLower(title); title != "" && !seen[key] {
				seen[key] = true
				out = append(out, title)
			}
		}
		return s
	})
	return out
}

// RenameLinks points links at a new title, keeping headings and aliases.
func RenameLinks(content, oldTitle, newTitle string) string {
	return eachProse(content, func(s string) string {
		return linkPattern.ReplaceAllStringFunc(s, func(link string) string {
			m := linkPattern.FindStringSubmatch(link)
			if !strings.EqualFold(strings.TrimSpace(m[1]), oldTitle) {
				return link
			}
			return "[[" + newTitle + m[2] + "]]"
		})
	})
}

// LinkAt returns the title of the link covering byte offset col of line.
func LinkAt(line string, col int) (string, bool) {
	for _, m := range linkPattern.FindAllStringSubmatchIndex(line, -1) {
		if col >= m[0] && col <= m[1] {
			return strings.TrimSpace(line[m[2]:m[3]]), true
		}
	}
	return "", false
}

// eachProse applies f to the parts of content outside fenced and inline code.
func eachProse(content string, f func(string) string) string {
	lines := strings.Split(content, "\n")
	fence := ""
	for i, line := range lines {
		if mark := FenceMark(line); fence == "" && mark != "" {
			fence = mark
			continue
		} else if fence != "" {
			if mark != "" && mark[0] == fence[0] && len(mark) >= len(fence) && strings.TrimSpace(line) == mark {
				fence = ""
			}
			continue
		}
		parts := strings.Split(line, "`") // odd parts are inline code
		for j := range parts {
			if j%2 == 0 || j == len(parts)-1 {
				parts[j] = f(parts[j])
			}
		}
		lines[i] = strings.Join(parts, "`")
	}
	return strings.Join(lines, "\n")
}

// FenceMark returns the run of ` or ~ that opens or closes a code fence.
func FenceMark(line string) string {
	s := strings.TrimLeft(line, " ")
	for _, c := range []string{"`", "~"} {
		if n := len(s) - len(strings.TrimLeft(s, c)); n >= 3 {
			return s[:n]
		}
	}
	return ""
}

var checkbox = regexp.MustCompile(`^(\s*(?:[-*+]|\d+[.)])\s+\[)([ xX])(\](?:\s|$))`)

// ToggleCheckbox flips a checklist line; ok is false for any other line.
func ToggleCheckbox(line string) (out string, ok bool) {
	m := checkbox.FindStringSubmatch(line)
	if m == nil {
		return line, false
	}
	mark := "x"
	if m[2] != " " {
		mark = " "
	}
	return m[1] + mark + m[3] + line[len(m[0]):], true
}

// Count returns the number of words and characters.
func Count(content string) (words, chars int) {
	return len(strings.Fields(content)), len([]rune(content))
}

// Repository persists notes with their tags, links and attachments. Every
// write that can affect links re-resolves them in the same transaction.
type Repository interface {
	Create(ctx context.Context, ns ...Note) error // all or none
	Get(ctx context.Context, id string) (Note, error)
	// Daily returns the note for a day, or domain.ErrNotFound.
	Daily(ctx context.Context, workspaceID string, d domain.Date) (Note, error)
	// List returns notes without content, most recently updated first.
	List(ctx context.Context, workspaceID string) ([]Note, error)
	// ListFull returns notes with content.
	ListFull(ctx context.Context, workspaceID string) ([]Note, error)
	// SaveContent stores content if the note is still at revision, and returns
	// the new revision; otherwise it returns domain.ErrConflict.
	SaveContent(ctx context.Context, id, content string, revision int, now time.Time) (int, error)
	// Update changes everything except Content. Renaming a note rewrites the
	// links that point to it.
	Update(ctx context.Context, id string, change func(*Note) error) (Note, error)
	Delete(ctx context.Context, id string) error

	Links(ctx context.Context, workspaceID string) ([]Link, error)

	Attach(ctx context.Context, a Attachment, data []byte) error
	Attachments(ctx context.Context, workspaceID string) ([]Attachment, error)
	AttachmentData(ctx context.Context, id string) (Attachment, []byte, error)
	DeleteAttachment(ctx context.Context, id string) error
}
