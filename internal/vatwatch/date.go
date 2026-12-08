package vatwatch

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a calendar day written YYYY-MM-DD. Written that way, two dates
// compare correctly as plain strings, which is all the ledger needs; the time
// package is used only to move between days, months and years.
type Date string

const isoLayout = "2006-01-02"

// ParseDate accepts YYYY-MM-DD, YYYY/MM/DD and the month-first M/D/YYYY that
// Philippine spreadsheets export. A day-first date whose day is above twelve is
// refused, not guessed at; one whose day is twelve or under cannot be told
// apart from month-first, which is why the import screen says month-first.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("the date is empty")
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '/' })
	if len(parts) != 3 {
		return "", fmt.Errorf("%q is not a date; use YYYY-MM-DD", raw)
	}
	var year, month, day string
	switch {
	case len(parts[0]) == 4:
		year, month, day = parts[0], parts[1], parts[2]
	case len(parts[2]) == 4 && strings.Contains(s, "/"):
		month, day, year = parts[0], parts[1], parts[2]
	default:
		return "", fmt.Errorf("%q is not a date; use YYYY-MM-DD", raw)
	}
	y, errY := strconv.Atoi(year)
	m, errM := strconv.Atoi(month)
	d, errD := strconv.Atoi(day)
	if errY != nil || errM != nil || errD != nil {
		return "", fmt.Errorf("%q is not a date; use YYYY-MM-DD", raw)
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return "", fmt.Errorf("%q is not a day on the calendar (dates with slashes are read month first)", raw)
	}
	if y < 2000 || y > 2100 {
		return "", fmt.Errorf("%q is outside the years this tool keeps (2000 to 2100)", raw)
	}
	return fromTime(t), nil
}

// Today is the current day on this machine's own clock.
func Today() Date { return FromLocal(time.Now()) }

// FromLocal is the calendar day of t where t was taken.
func FromLocal(t time.Time) Date {
	return Date(t.Format(isoLayout))
}

func fromTime(t time.Time) Date { return Date(t.Format(isoLayout)) }

// Time is midnight UTC on the day. A Date that did not come from ParseDate
// gives the zero time.
func (d Date) Time() time.Time {
	t, _ := time.Parse(isoLayout, string(d))
	return t
}

// AddDays moves n days along the calendar.
func (d Date) AddDays(n int) Date { return fromTime(d.Time().AddDate(0, 0, n)) }

// Year is the calendar year.
func (d Date) Year() int { return d.Time().Year() }

// MonthIndex numbers months continuously, year × 12 + (month − 1), so that
// "three months earlier" is a subtraction.
func (d Date) MonthIndex() int {
	t := d.Time()
	return t.Year()*12 + int(t.Month()) - 1
}

// MonthStart is the first day of a numbered month.
func MonthStart(index int) Date {
	return fromTime(time.Date(index/12, time.Month(index%12+1), 1, 0, 0, 0, 0, time.UTC))
}

// MonthEnd is the last day of a numbered month.
func MonthEnd(index int) Date { return MonthStart(index + 1).AddDays(-1) }

// MonthLabel is a numbered month as YYYY-MM.
func MonthLabel(index int) string { return string(MonthStart(index))[:7] }

// WindowStart is the first day of the twelve months ending on d: the day after
// d, one year earlier. For 8 December 2026 that is 9 December 2025; for
// 29 February 2024 it is 1 March 2023.
func (d Date) WindowStart() Date {
	return fromTime(d.Time().AddDate(0, 0, 1).AddDate(-1, 0, 0))
}

// WindowExit is the first day on which a sale dated d is no longer inside the
// twelve months ending that day.
func (d Date) WindowExit() Date {
	// Start a few days short of a year on and walk forward, so a leap day
	// cannot make the answer a day late.
	exit := fromTime(d.Time().AddDate(1, 0, -3))
	for exit.WindowStart() <= d {
		exit = exit.AddDays(1)
	}
	return exit
}

// DaysUntil is how many days from d to other; negative when other is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.Time().Sub(d.Time()).Hours() / 24)
}
