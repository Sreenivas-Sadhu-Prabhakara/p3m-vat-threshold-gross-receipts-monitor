package vatwatch

import "testing"

func TestParseDate(t *testing.T) {
	good := map[string]Date{
		"2026-12-08":   "2026-12-08",
		" 2026-01-31 ": "2026-01-31",
		"2026/3/5":     "2026-03-05",
		"12/8/2026":    "2026-12-08", // month first
		"1/31/2026":    "2026-01-31",
		"2024-02-29":   "2024-02-29",
	}
	for raw, want := range good {
		got, err := ParseDate(raw)
		if err != nil || got != want {
			t.Errorf("ParseDate(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	bad := []string{
		"", "tomorrow", "2026-13-01", "2026-02-30", "2025-02-29",
		"31/1/2026",  // day first: month 31 does not exist, so refused rather than guessed
		"08-12-2026", // hyphens are year first only
		"1999-12-31", "2101-01-01", "2026-12", "2026-12-08-01",
	}
	for _, raw := range bad {
		if got, err := ParseDate(raw); err == nil {
			t.Errorf("ParseDate(%q) = %q; want an error", raw, got)
		}
	}
}

func TestWindowStartIsTheDayAfterAYearBefore(t *testing.T) {
	cases := map[Date]Date{
		"2026-12-08": "2025-12-09",
		"2026-12-31": "2026-01-01", // a full calendar year is one window
		"2024-02-29": "2023-03-01",
		"2025-02-28": "2024-03-01", // the leap day a year back is outside
		"2024-02-28": "2023-03-01",
	}
	for day, want := range cases {
		if got := day.WindowStart(); got != want {
			t.Errorf("%s.WindowStart() = %s; want %s", day, got, want)
		}
	}
}

func TestWindowExitIsTheFirstDayASaleIsNoLongerCounted(t *testing.T) {
	for _, day := range []Date{"2025-02-01", "2024-02-29", "2024-02-28", "2023-03-01", "2025-12-31", "2023-02-28"} {
		exit := day.WindowExit()
		if exit.WindowStart() <= day {
			t.Errorf("%s is still inside the window ending %s", day, exit)
		}
		if before := exit.AddDays(-1); before.WindowStart() > day {
			t.Errorf("%s had already left the window ending %s, so %s is a day late", day, before, exit)
		}
	}
	if got := Date("2025-02-01").WindowExit(); got != "2026-02-01" {
		t.Errorf("WindowExit = %s; want 2026-02-01", got)
	}
}

func TestMonthHelpers(t *testing.T) {
	index := Date("2026-11-15").MonthIndex()
	if MonthStart(index) != "2026-11-01" || MonthEnd(index) != "2026-11-30" {
		t.Errorf("November 2026 runs %s to %s", MonthStart(index), MonthEnd(index))
	}
	if MonthStart(index+2) != "2027-01-01" || MonthLabel(index+2) != "2027-01" {
		t.Errorf("two months on is %s (%s)", MonthStart(index+2), MonthLabel(index+2))
	}
	if MonthEnd(Date("2024-02-10").MonthIndex()) != "2024-02-29" {
		t.Error("February 2024 should end on the 29th")
	}
	if got := Date("2026-12-08").DaysUntil("2026-12-31"); got != 23 {
		t.Errorf("DaysUntil = %d; want 23", got)
	}
	if got := Date("2026-12-08").DaysUntil("2026-11-30"); got != -8 {
		t.Errorf("DaysUntil = %d; want -8", got)
	}
	if LongDate("2026-12-08") != "8 December 2026" || LongMonth("2027-07") != "July 2027" {
		t.Errorf("long forms: %q, %q", LongDate("2026-12-08"), LongMonth("2027-07"))
	}
}
