package views

import (
	"testing"
	"time"
)

func TestMonthGrid(t *testing.T) {
	for _, c := range []struct {
		month       string
		weeks       int
		first, last string
	}{
		{"2026-12", 5, "2026-11-30", "2027-01-03"}, // starts on Tuesday
		{"2026-02", 5, "2026-01-26", "2026-03-01"}, // starts on Sunday
		{"2027-03", 5, "2027-03-01", "2027-04-04"}, // starts on Monday
	} {
		m, _ := time.Parse("2006-01", c.month)
		w := CalendarView{Month: m}.weeks()
		first, last := w[0][0].Date.Format("2006-01-02"), w[len(w)-1][6].Date.Format("2006-01-02")
		if len(w) != c.weeks || first != c.first || last != c.last {
			t.Errorf("%s: %d weeks %s → %s", c.month, len(w), first, last)
		}
		for _, wk := range w {
			if len(wk) != 7 {
				t.Errorf("%s: week of %d days", c.month, len(wk))
			}
		}
	}
}
