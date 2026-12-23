package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/bugloper/terminote/internal/domain"
	"github.com/bugloper/terminote/internal/domain/task"
	"github.com/bugloper/terminote/internal/tui/components"
)

// calendar draws the month around the selected day, and that day's agenda.
func calendar(c Context) Page {
	st := c.Styles
	p := Page{Title: "Calendar"}
	open, journal := map[domain.Date]int{}, map[domain.Date]bool{}
	for _, t := range c.Data.LiveTasks() {
		if t.Open() && t.DueDate != nil {
			open[*t.DueDate]++
		}
	}
	for _, n := range c.Data.Notes {
		if n.DailyDate != nil {
			journal[*n.DailyDate] = true
		}
	}
	first := domain.Date{Year: c.Day.Year, Month: c.Day.Month, Day: 1}
	offset := int(first.Weekday())
	weekday := time.Sunday
	if c.Config.WeekStart == "monday" {
		offset, weekday = (offset+6)%7, time.Monday
	}
	cell := max(4, min(8, c.Width/7))
	p.text(st.Strong.Render(first.Time().Format("January 2006")), "")
	header := ""
	for i := range 7 {
		header += components.Fit(((weekday + time.Weekday(i)) % 7).String()[:3], cell)
	}
	p.text(st.Muted.Render(header))
	for d := first.AddDays(-offset); d.Compare(first) < 0 || d.Month == first.Month; {
		var row strings.Builder
		for range 7 {
			text := fmt.Sprintf("%2d", d.Day)
			style := st.Text
			switch {
			case d.Month != first.Month:
				style = st.Faint
			case open[d] > 0 && d.Compare(c.today()) < 0:
				style = st.Danger
			case open[d] > 0:
				style = st.Warning
			}
			if open[d] > 0 {
				text += "•"
			} else if journal[d] {
				text += "'"
			}
			if d == c.today() {
				style = style.Bold(true).Underline(true)
			}
			text = components.Fit(text, 3)
			if d == c.Day {
				style = style.Reverse(true)
			}
			row.WriteString(style.Render(text) + strings.Repeat(" ", cell-3))
			d = d.AddDays(1)
		}
		p.text(row.String())
	}
	p.text("", st.Muted.Render("• task due   ' daily note   , . change month"))
	p.heading(c, c.Day.Time().Format("Monday, 2 January"))
	due := dueOn(c, c.Day)
	for _, t := range due {
		icon, style := statusIcon(st, t.Status)
		p.text(style.Render(icon) + " " + st.Text.Render(t.Title))
	}
	if len(due) == 0 {
		p.text(st.Muted.Render("Nothing due"))
	}
	return p
}

// dueOn returns the tasks due on d, finished or not.
func dueOn(c Context, d domain.Date) []task.Task {
	var out []task.Task
	for _, t := range c.Data.LiveTasks() {
		if t.DueDate != nil && *t.DueDate == d {
			out = append(out, t)
		}
	}
	return out
}

// completedOn returns the tasks finished on d in the user's time zone.
func completedOn(c Context, d domain.Date) []task.Task {
	var out []task.Task
	for _, t := range c.Data.LiveTasks() {
		if t.CompletedAt != nil && domain.DateOf(t.CompletedAt.In(c.Now.Location())) == d {
			out = append(out, t)
		}
	}
	return out
}

func dayPage(c Context, id string) Page {
	d, err := domain.ParseDate(id)
	if err != nil {
		p := Page{Title: "Day"}
		p.empty(c, "This is not a valid date.")
		return p
	}
	p := Page{Title: d.Time().Format("2 January 2006")}
	p.text(c.Styles.Strong.Render(d.Time().Format("Monday, 2 January 2006")))
	p.heading(c, "Due")
	if due := dueOn(c, d); len(due) > 0 {
		p.tree(c, due, true)
	} else {
		p.text(c.Styles.Muted.Render("Nothing due") + "   " + c.Styles.Accent.Render("n") + c.Styles.Muted.Render(" New task for this day"))
	}
	p.heading(c, "Journal")
	p.dailyRow(c, d)
	return p
}
