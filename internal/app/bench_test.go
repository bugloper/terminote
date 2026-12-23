package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bugloper/terminote/internal/application/notes"
	"github.com/bugloper/terminote/internal/domain/task"
)

// BenchmarkLargeDatabase measures loading and searching 5,000 notes and 2,000
// tasks.
func BenchmarkLargeDatabase(b *testing.B) {
	a := openTest(b)
	ctx := b.Context()
	var docs []notes.Imported
	for i := range 5_000 {
		docs = append(docs, notes.Imported{Title: fmt.Sprint("Note ", i), Content: strings.Repeat(fmt.Sprintf("word%d and [[Note %d]] ", i%700, i/2), 40), Tags: []string{fmt.Sprint("tag", i%50)}})
	}
	if _, _, err := a.Notes.Import(ctx, docs); err != nil {
		b.Fatal(err)
	}
	for i := range 2_000 {
		if _, err := a.Tasks.Create(ctx, task.Draft{Title: fmt.Sprint("Task ", i)}); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("load", func(b *testing.B) {
		for b.Loop() {
			if _, err := a.Library.Load(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("search", func(b *testing.B) {
		for b.Loop() {
			if _, err := a.Search.Search(ctx, "word12 not", 50); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("complete", func(b *testing.B) {
		ts, err := a.Tasks.List(ctx)
		if err != nil {
			b.Fatal(err)
		}
		for i := 0; b.Loop(); i++ {
			if err := a.Tasks.SetStatus(ctx, task.Done, ts[i%len(ts)].ID); err != nil {
				b.Fatal(err)
			}
		}
	})
}
