package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/application/library"
	"github.com/bugloper/terminote/internal/config"
	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/note"
	"github.com/bugloper/terminote/internal/domain/project"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/tui/screens"
)

// BenchmarkLargeWorkspace measures one key press plus a frame with 10,000
// tasks, 5,000 notes and 100 projects.
func BenchmarkLargeWorkspace(b *testing.B) {
	now := time.Now()
	data := &library.Snapshot{}
	for i := range 100 {
		data.Projects = append(data.Projects, project.Project{ID: fmt.Sprint("p", i), Name: fmt.Sprint("Project ", i), Color: "blue", Status: project.Active})
	}
	for i := range 10_000 {
		due := domain.DateOf(now).AddDays(i%60 - 30)
		t := task.Task{ID: fmt.Sprint("t", i), Title: fmt.Sprint("Task ", i), ProjectID: fmt.Sprint("p", i%100), Status: task.Todo, DueDate: &due, Position: i}
		if i%5 != 0 {
			t.ParentID = fmt.Sprint("t", i-i%5)
			t.ProjectID = fmt.Sprint("p", (i-i%5)%100)
		}
		data.Tasks = append(data.Tasks, t)
	}
	for i := range 5_000 {
		data.Notes = append(data.Notes, note.Note{ID: fmt.Sprint("n", i), Title: fmt.Sprint("Note ", i), ProjectID: fmt.Sprint("p", i%100), UpdatedAt: now})
	}
	cfg, err := config.Load(b.TempDir()+"/none.yaml", false)
	if err != nil {
		b.Fatal(err)
	}
	for _, r := range []screens.Route{{Kind: screens.Overview}, {Kind: screens.Tasks}, {Kind: screens.Notes}, {Kind: screens.Project, ID: "p1"}, {Kind: screens.Calendar}} {
		b.Run(string(r.Kind), func(b *testing.B) {
			m := New(context.Background(), Options{Config: cfg, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now})
			m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
			m.data, m.loaded = data, true
			m.navigate(r)
			for b.Loop() {
				m.Update(keyOf("j"))
				m.View()
			}
		})
	}
}
