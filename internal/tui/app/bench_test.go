package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bugloper/terminote/internal/domain/project"
)

// BenchmarkFrame measures one key press and redraw on a large terminal.
func BenchmarkFrame(b *testing.B) {
	for _, overlay := range []string{"none", "help", "form"} {
		b.Run(overlay, func(b *testing.B) {
			m := New(b.Context(), Options{Theme: "dark", DefaultView: "overview", Location: time.UTC})
			for i := range 200 {
				m.projects = append(m.projects, benchProject(i))
			}
			m.loaded = true
			m.Update(tea.WindowSizeMsg{Width: 240, Height: 70})
			switch overlay {
			case "help":
				m.help = true
			case "form":
				m.openForm()
				m.form.Update(tea.PasteMsg{Content: strings.Repeat("wide 語 ", 20)})
			}
			for b.Loop() {
				m.Update(press("j"))
				m.View()
			}
		})
	}
}

func benchProject(i int) project.Project {
	return project.Project{ID: fmt.Sprint(i), Name: fmt.Sprintf("Project %d", i), Color: "blue", Status: project.Active}
}
