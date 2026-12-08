package vatwatch

import (
	"fmt"
	"sort"
)

// Level is how close a measure stands to the threshold.
type Level string

const (
	Clear    Level = "clear"    // below the first alert level
	Watch    Level = "watch"    // at or above the first
	Near     Level = "near"     // at or above the second
	Critical Level = "critical" // at or above the third, not yet over
	Crossed  Level = "crossed"  // above the threshold
)

// Gauge is one measure of sales against the threshold.
type Gauge struct {
	From     Date  `json:"from"`
	To       Date  `json:"to"`
	Total    int64 `json:"totalCentavos"`    // sales that count toward the threshold
	Exempt   int64 `json:"exemptCentavos"`   // sales left out as exempt in their own right
	PctBp    int64 `json:"pctBp"`            // Total as a share of the threshold
	Headroom int64 `json:"headroomCentavos"` // threshold − Total; negative once over
	Level    Level `json:"level"`
}

// Breach is the first day the twelve-month total stood above the threshold,
// and the two dates that follow from it.
type Breach struct {
	Date  Date  `json:"date"`
	Total int64 `json:"totalCentavos"` // the twelve-month total on that day
	// LiableFrom is the first day of the month after the crossing.
	LiableFrom Date `json:"liableFrom"`
	// RegisterBy is the end of the month DeadlineMonthsAfter months on.
	RegisterBy Date `json:"registerBy"`
	// DaysLeft counts from the as-of date to RegisterBy; negative is overdue.
	DaysLeft int `json:"daysLeft"`
}

// Exposure estimates the VAT on sales made while liable but not registered.
// It is the tax alone, before any surcharge, interest or compromise penalty.
type Exposure struct {
	From  Date  `json:"from"`
	To    Date  `json:"to"`
	Sales int64 `json:"salesCentavos"`
	// OnTop is the rate applied to the sales as recorded.
	OnTop int64 `json:"onTopCentavos"`
	// Inclusive is the tax if the recorded sales are treated as already
	// containing it: sales × rate ÷ (1 + rate).
	Inclusive int64 `json:"inclusiveCentavos"`
}

// Pace projects recent sales forward. It is an average, not a forecast.
type Pace struct {
	Available      bool   `json:"available"`
	Months         int    `json:"months"` // complete months actually averaged
	MonthlyAverage int64  `json:"monthlyAverageCentavos"`
	Next12         int64  `json:"next12Centavos"`
	Next12Over     bool   `json:"next12Over"`
	RollingCross   string `json:"rollingCross"` // YYYY-MM the twelve-month total would cross, or ""
	YearEnd        int64  `json:"yearEndCentavos"`
	YearCross      string `json:"yearCross"` // YYYY-MM the calendar-year total would cross, or ""
}

// MonthRow is one calendar month of the last twelve.
type MonthRow struct {
	Month   string `json:"month"` // YYYY-MM
	Counted int64  `json:"countedCentavos"`
	Exempt  int64  `json:"exemptCentavos"`
	// Rolling is the twelve-month total at the end of the month, or at the
	// as-of date for the month still running.
	Rolling int64 `json:"rollingCentavos"`
	Level   Level `json:"level"`
}

// Alert is one thing the owner should read, worst first.
type Alert struct {
	Level string `json:"level"` // red, amber, ok or info
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Status is the full answer for one date.
type Status struct {
	AsOf      Date  `json:"asOf"`
	Threshold int64 `json:"thresholdCentavos"`
	TiersBp   []int `json:"tiersBp"`
	// Rolling is the twelve months ending on the as-of date: the measure
	// section 236(G) tests for mandatory registration.
	Rolling Gauge `json:"rolling"`
	// Year is the calendar year to date: the "gross annual sales" of section
	// 109 and the measure the 8% income tax option is tested on.
	Year           Gauge      `json:"year"`
	Breach         *Breach    `json:"breach"`
	YearBreach     Date       `json:"yearBreach"` // first day this calendar year's total stood over, or ""
	Registered     bool       `json:"registered"`
	RegisteredFrom Date       `json:"registeredFrom"`
	Exposure       *Exposure  `json:"exposure"`
	Pace           Pace       `json:"pace"`
	Months         []MonthRow `json:"months"`
	Alerts         []Alert    `json:"alerts"`
	// Entries is how many entries are in these figures; Later is how many are
	// dated after the as-of date and so are not.
	Entries int `json:"entries"`
	Later   int `json:"later"`
}

type dayTotal struct {
	date   Date
	amount int64
}

// Assess works out everything the tool says about a ledger on one date. Only
// entries dated on or before asOf are read.
func Assess(l *Ledger, asOf Date) Status {
	set := l.Settings
	st := Status{AsOf: asOf, Threshold: set.Threshold, TiersBp: set.TiersBp, Alerts: []Alert{}}

	perDay := map[Date]int64{}
	counted := map[int]int64{} // month index → counted sales
	exempt := map[int]int64{}
	var exemptDays []dayTotal
	for _, entry := range l.Entries {
		if entry.Date > asOf {
			st.Later++
			continue
		}
		st.Entries++
		if entry.Class == Exempt {
			exempt[entry.Date.MonthIndex()] += entry.Amount
			exemptDays = append(exemptDays, dayTotal{entry.Date, entry.Amount})
			continue
		}
		perDay[entry.Date] += entry.Amount
		counted[entry.Date.MonthIndex()] += entry.Amount
	}
	days := make([]dayTotal, 0, len(perDay))
	for date, amount := range perDay {
		days = append(days, dayTotal{date, amount})
	}
	sort.Slice(days, func(a, b int) bool { return days[a].date < days[b].date })

	// The two gauges.
	yearStart := MonthStart(asOf.Year() * 12)
	st.Rolling = gauge(days, exemptDays, asOf.WindowStart(), asOf, set)
	st.Year = gauge(days, exemptDays, yearStart, asOf, set)

	// The crossing, if there has been one.
	if date, total, ok := firstBreach(days, set.Threshold, asOf); ok {
		month := date.MonthIndex()
		st.Breach = &Breach{
			Date:       date,
			Total:      total,
			LiableFrom: MonthStart(month + 1),
			RegisterBy: MonthEnd(month + set.DeadlineMonthsAfter),
		}
		st.Breach.DaysLeft = asOf.DaysUntil(st.Breach.RegisterBy)
	}
	var running int64
	for _, day := range days {
		if day.date < yearStart {
			continue
		}
		running += day.amount
		if running > set.Threshold {
			st.YearBreach = day.date
			break
		}
	}

	st.RegisteredFrom = set.VATRegisteredFrom
	st.Registered = set.VATRegisteredFrom != "" && set.VATRegisteredFrom <= asOf

	// Sales made while liable and not yet registered.
	if st.Breach != nil {
		to := asOf
		if set.VATRegisteredFrom != "" && set.VATRegisteredFrom.AddDays(-1) < to {
			to = set.VATRegisteredFrom.AddDays(-1)
		}
		if to >= st.Breach.LiableFrom {
			sales := sumBetween(days, st.Breach.LiableFrom, to)
			if sales > 0 {
				st.Exposure = &Exposure{
					From:      st.Breach.LiableFrom,
					To:        to,
					Sales:     sales,
					OnTop:     MulBp(sales, set.VATRateBp),
					Inclusive: divRound(sales*int64(set.VATRateBp), 10_000+int64(set.VATRateBp)),
				}
			}
		}
	}

	st.Pace = pace(days, counted, asOf, set, st.Year.Total, st.Breach != nil, st.YearBreach != "")

	// The last twelve calendar months.
	thisMonth := asOf.MonthIndex()
	for month := thisMonth - 11; month <= thisMonth; month++ {
		end := MonthEnd(month)
		if end > asOf {
			end = asOf
		}
		rolling := sumBetween(days, end.WindowStart(), end)
		st.Months = append(st.Months, MonthRow{
			Month:   MonthLabel(month),
			Counted: counted[month],
			Exempt:  exempt[month],
			Rolling: rolling,
			Level:   levelFor(rolling, set),
		})
	}

	st.Alerts = alerts(st, set)
	return st
}

func gauge(days, exemptDays []dayTotal, from, to Date, set Settings) Gauge {
	total := sumBetween(days, from, to)
	return Gauge{
		From:     from,
		To:       to,
		Total:    total,
		Exempt:   sumBetween(exemptDays, from, to),
		PctBp:    PctBp(total, set.Threshold),
		Headroom: set.Threshold - total,
		Level:    levelFor(total, set),
	}
}

func sumBetween(days []dayTotal, from, to Date) int64 {
	var sum int64
	for _, day := range days {
		if day.date >= from && day.date <= to {
			sum += day.amount
		}
	}
	return sum
}

// levelFor places a total against the threshold and the three alert levels.
// The threshold itself is not over: the Code exempts sales that "do not
// exceed" it, so exactly three million pesos is still inside.
func levelFor(total int64, set Settings) Level {
	if total > set.Threshold {
		return Crossed
	}
	level := Clear
	names := []Level{Watch, Near, Critical}
	for i, tier := range set.TiersBp {
		if i < len(names) && total*10_000 >= int64(tier)*set.Threshold {
			level = names[i]
		}
	}
	return level
}

// firstBreach finds the first day, on or before asOf, on which the sales of
// the twelve months ending that day stood above the threshold.
//
// The twelve-month total only changes on a day with an entry or on the day an
// entry drops out of the window, so those are the only days examined. days
// must be in date order.
func firstBreach(days []dayTotal, threshold int64, asOf Date) (Date, int64, bool) {
	seen := map[Date]bool{}
	var candidates []Date
	add := func(date Date) {
		if date <= asOf && !seen[date] {
			seen[date] = true
			candidates = append(candidates, date)
		}
	}
	for _, day := range days {
		add(day.date)
		if day.amount < 0 {
			// A return leaving the window pushes the total back up.
			add(day.date.WindowExit())
		}
	}
	sort.Slice(candidates, func(a, b int) bool { return candidates[a] < candidates[b] })

	var sum int64
	lo, hi := 0, 0
	for _, date := range candidates {
		for hi < len(days) && days[hi].date <= date {
			sum += days[hi].amount
			hi++
		}
		start := date.WindowStart()
		for lo < hi && days[lo].date < start {
			sum -= days[lo].amount
			lo++
		}
		if sum > threshold {
			return date, sum, true
		}
	}
	return "", 0, false
}

// pace averages the most recent complete calendar months and carries the
// average forward. A business that started inside the averaging window is
// averaged over the months it has actually traded, not the whole window.
func pace(days []dayTotal, counted map[int]int64, asOf Date, set Settings, yearTotal int64, breached, yearBreached bool) Pace {
	if len(days) == 0 {
		return Pace{}
	}
	thisMonth := asOf.MonthIndex()
	months := thisMonth - days[0].date.MonthIndex()
	if months > set.PaceMonths {
		months = set.PaceMonths
	}
	if months < 1 {
		return Pace{} // no complete month to average yet
	}
	var sum int64
	for month := thisMonth - months; month < thisMonth; month++ {
		sum += counted[month]
	}
	average := divRound(sum, int64(months))
	out := Pace{Available: true, Months: months, MonthlyAverage: average, Next12: average * 12}
	out.Next12Over = out.Next12 > set.Threshold

	// The month still running is taken at the average, or at what it has
	// already reached if that is more.
	monthToDate := counted[thisMonth]
	restOfMonth := average - monthToDate
	if restOfMonth < 0 {
		restOfMonth = 0
	}
	monthsLeft := 11 - thisMonth%12
	out.YearEnd = yearTotal + restOfMonth + average*int64(monthsLeft)
	if average <= 0 {
		return out
	}

	if !yearBreached {
		running := yearTotal + restOfMonth
		for month := thisMonth; month <= thisMonth+monthsLeft; month++ {
			if month > thisMonth {
				running += average
			}
			if running > set.Threshold {
				out.YearCross = MonthLabel(month)
				break
			}
		}
	}
	if !breached {
		bucket := func(month int) int64 {
			switch {
			case month > thisMonth:
				return average
			case month == thisMonth:
				return monthToDate + restOfMonth
			}
			return counted[month]
		}
		for month := thisMonth; month <= thisMonth+36; month++ {
			var rolling int64
			for back := 0; back < 12; back++ {
				rolling += bucket(month - back)
			}
			if rolling > set.Threshold {
				out.RollingCross = MonthLabel(month)
				break
			}
		}
	}
	return out
}

// LongDate writes a date for a person: "8 December 2026".
func LongDate(d Date) string { return d.Time().Format("2 January 2006") }

// LongMonth writes a YYYY-MM label for a person: "December 2026".
func LongMonth(label string) string {
	return Date(label + "-01").Time().Format("January 2006")
}

func pct(bp int64) string { return fmt.Sprintf("%d.%02d%%", bp/100, bp%100) }

func alerts(st Status, set Settings) []Alert {
	out := []Alert{}
	threshold := FormatPesos(set.Threshold)

	switch {
	case st.Breach != nil && !st.Registered:
		b := st.Breach
		var when string
		switch {
		case b.DaysLeft > 1:
			when = fmt.Sprintf("%d days from now", b.DaysLeft)
		case b.DaysLeft == 1:
			when = "tomorrow"
		case b.DaysLeft == 0:
			when = "today"
		case b.DaysLeft == -1:
			when = "1 day ago"
		default:
			when = fmt.Sprintf("%d days ago", -b.DaysLeft)
		}
		text := fmt.Sprintf("Sales for the twelve months ending %s came to %s, above the %s threshold. "+
			"On the rule as this tool is set, VAT applies to your sales from %s and your BIR registration should be updated by %s — %s. "+
			"Check both dates against current BIR rules.",
			LongDate(b.Date), FormatPesos(b.Total), threshold, LongDate(b.LiableFrom), LongDate(b.RegisterBy), when)
		if st.Rolling.Level != Crossed {
			text += " The twelve-month total has since come back under the line; that does not undo the crossing."
		}
		if st.RegisteredFrom != "" {
			text += fmt.Sprintf(" You have recorded VAT registration from %s, which is after the date you are looking at.", LongDate(st.RegisteredFrom))
		}
		title := "Over the line: VAT registration is required"
		if b.DaysLeft < 0 {
			title = "Over the line and past the register-by date"
		}
		out = append(out, Alert{"red", title, text})
	case st.Registered:
		text := fmt.Sprintf("You have recorded VAT registration from %s. The gauges are kept for reference; they no longer decide anything.", LongDate(st.RegisteredFrom))
		if st.Breach != nil && st.RegisteredFrom <= st.Breach.RegisterBy {
			text += fmt.Sprintf(" That is on or before the register-by date of %s.", LongDate(st.Breach.RegisterBy))
		}
		out = append(out, Alert{"ok", "VAT-registered", text})
	}

	if e := st.Exposure; e != nil {
		out = append(out, Alert{"red", "Sales made while liable but not registered",
			fmt.Sprintf("From %s to %s you recorded %s of sales that count. At %s that is %s of VAT if it is charged on top, or %s if the recorded sales are treated as already including it — "+
				"owed without input tax credits under section 236(G), and before any surcharge, interest or penalty, none of which this tool computes.",
				LongDate(e.From), LongDate(e.To), FormatPesos(e.Sales), pct(int64(set.VATRateBp)), FormatPesos(e.OnTop), FormatPesos(e.Inclusive))})
	}

	if st.YearBreach != "" {
		out = append(out, Alert{"amber", fmt.Sprintf("Calendar year %d passed the threshold on %s", st.AsOf.Year(), LongDate(st.YearBreach)),
			"If you are a sole proprietor or professional on the 8% income tax option, that option is only open while gross sales for the year stay within the VAT threshold. Ask your accountant how this year's income tax and percentage tax are recomputed."})
	}

	if st.Breach == nil && !st.Registered {
		if st.Rolling.Level != Clear {
			out = append(out, Alert{tierColour(st.Rolling.Level),
				fmt.Sprintf("%s of the threshold on the twelve-month measure", pct(st.Rolling.PctBp)),
				fmt.Sprintf("Sales for the twelve months ending %s are %s. You can sell %s more inside that window before the total passes %s.",
					LongDate(st.AsOf), FormatPesos(st.Rolling.Total), FormatPesos(st.Rolling.Headroom), threshold)})
		}
		if st.Year.Level != Clear && st.Year.Level != Crossed {
			out = append(out, Alert{tierColour(st.Year.Level),
				fmt.Sprintf("%s of the threshold for calendar year %d", pct(st.Year.PctBp), st.AsOf.Year()),
				fmt.Sprintf("Sales since 1 January are %s, leaving %s before the year's total passes %s.",
					FormatPesos(st.Year.Total), FormatPesos(st.Year.Headroom), threshold)})
		}
		if p := st.Pace; p.Available && (p.RollingCross != "" || p.Next12Over) {
			text := fmt.Sprintf("Your sales that count averaged %s a month over the last %d complete month(s).", FormatPesos(p.MonthlyAverage), p.Months)
			title := "At your recent pace the next twelve months exceed the threshold"
			if p.RollingCross != "" {
				title = fmt.Sprintf("At your recent pace you cross in %s", LongMonth(p.RollingCross))
				text += fmt.Sprintf(" Carried forward, the twelve-month total passes %s during %s.", threshold, LongMonth(p.RollingCross))
			}
			if p.Next12Over {
				text += fmt.Sprintf(" Twelve months at that pace is %s. Section 236(G) also requires registration where there are reasonable grounds to believe the next twelve months will exceed the threshold; an average is a warning, not a finding.", FormatPesos(p.Next12))
			}
			out = append(out, Alert{"amber", title, text})
		}
		if len(out) == 0 {
			out = append(out, Alert{"ok", "Inside the threshold",
				fmt.Sprintf("Sales for the twelve months ending %s are %s, %s of %s. Headroom: %s.",
					LongDate(st.AsOf), FormatPesos(st.Rolling.Total), pct(st.Rolling.PctBp), threshold, FormatPesos(st.Rolling.Headroom))})
		}
	}

	if st.Later > 0 {
		out = append(out, Alert{"info", fmt.Sprintf("%d entries are dated after %s", st.Later, LongDate(st.AsOf)),
			"They are in the ledger but not in these figures. Move the as-of date forward to include them."})
	}
	return out
}

func tierColour(level Level) string {
	if level == Critical {
		return "red"
	}
	return "amber"
}
