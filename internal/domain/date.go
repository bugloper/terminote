package domain

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a calendar day with no time zone, as used for start and due dates.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the calendar day of t in t's own location.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// ParseDate reads a YYYY-MM-DD date.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, &ValidationError{"date", "must be a valid YYYY-MM-DD date"}
	}
	return DateOf(t), nil
}

// ParseDateInput reads what a person types: a date, "today", "tomorrow", "+3"
// (days from now) or a weekday, meaning its next occurrence. Empty means none.
func ParseDateInput(field, s string, today Date) (*Date, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	var d Date
	switch {
	case s == "":
		return nil, nil
	case s == "today":
		d = today
	case s == "tomorrow":
		d = today.AddDays(1)
	case strings.HasPrefix(s, "+"):
		n, err := strconv.Atoi(strings.TrimSuffix(s[1:], "d"))
		if err != nil || n < 0 || n > 36500 {
			return nil, &ValidationError{field, "must be a number of days, such as +3"}
		}
		d = today.AddDays(n)
	default:
		for wd := time.Sunday; wd <= time.Saturday; wd++ {
			name := strings.ToLower(wd.String())
			if s == name || s == name[:3] {
				d = today.AddDays((int(wd)-int(today.Weekday())+6)%7 + 1)
				return &d, nil
			}
		}
		var err error
		if d, err = ParseDate(s); err != nil {
			return nil, &ValidationError{field, "must be YYYY-MM-DD, today, tomorrow, +days or a weekday"}
		}
	}
	return &d, nil
}

func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day) }

// Time returns midnight UTC on d, for arithmetic and formatting.
func (d Date) Time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// AddDays returns the date n days later.
func (d Date) AddDays(n int) Date { return DateOf(d.Time().AddDate(0, 0, n)) }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return d.Time().Weekday() }

// Compare orders dates chronologically.
func (d Date) Compare(o Date) int {
	return cmp.Or(cmp.Compare(d.Year, o.Year), cmp.Compare(d.Month, o.Month), cmp.Compare(d.Day, o.Day))
}

// DaysUntil returns the number of days from d to o.
func (d Date) DaysUntil(o Date) int { return int(o.Time().Sub(d.Time()).Hours() / 24) }

// CompareOptional orders optional dates, with missing ones last.
func CompareOptional(a, b *Date) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return a.Compare(*b)
}

// CheckRange rejects a due date before its start date.
func CheckRange(start, due *Date) error {
	if start != nil && due != nil && due.Compare(*start) < 0 {
		return &ValidationError{"due date", "must not be before the start date"}
	}
	return nil
}
