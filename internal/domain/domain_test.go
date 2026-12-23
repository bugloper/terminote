package domain

import "testing"

func TestParseDateInput(t *testing.T) {
	t.Parallel()
	today := Date{2026, 12, 23} // a Wednesday
	for in, want := range map[string]string{
		"today": "2026-12-23", "Tomorrow": "2026-12-24", "+10": "2027-01-02", "+3d": "2026-12-26",
		"wed": "2026-12-30", "thursday": "2026-12-24", "tue": "2026-12-29", "2028-02-29": "2028-02-29",
	} {
		d, err := ParseDateInput("due", in, today)
		if err != nil || d.String() != want {
			t.Errorf("%q = %v, %v; want %s", in, d, err, want)
		}
	}
	if d, err := ParseDateInput("due", " ", today); d != nil || err != nil {
		t.Errorf("empty = %v, %v", d, err)
	}
	for _, in := range []string{"2026-02-30", "soon", "+x", "+-1"} {
		if _, err := ParseDateInput("due", in, today); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
	if n := today.DaysUntil(Date{2027, 1, 1}); n != 9 {
		t.Errorf("DaysUntil = %d", n)
	}
}
