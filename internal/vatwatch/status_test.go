package vatwatch

import (
	"strings"
	"testing"
)

const peso = 100

// ledgerOf builds a ledger from "date amount-in-pesos [exempt]" lines.
func ledgerOf(t *testing.T, lines ...string) *Ledger {
	t.Helper()
	l := New()
	for _, line := range lines {
		fields := strings.Fields(line)
		amount, err := ParsePesos(fields[1])
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		entry := Entry{Date: Date(fields[0]), Amount: amount}
		if len(fields) > 2 {
			entry.Class = Class(fields[2])
		}
		if _, err := l.Add(entry); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	return l
}

// elevenMonthsAt280k is ₱280,000 on the 15th of January to November 2026:
// ₱2,800,000 after October, ₱3,080,000 after November.
func elevenMonthsAt280k(t *testing.T) *Ledger {
	months := []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "10", "11"}
	var lines []string
	for _, month := range months {
		lines = append(lines, "2026-"+month+"-15 280000")
	}
	return ledgerOf(t, lines...)
}

func TestExactlyTheThresholdIsNotOverIt(t *testing.T) {
	l := ledgerOf(t, "2026-03-01 1500000", "2026-06-01 1500000")
	st := Assess(l, "2026-06-30")
	if st.Rolling.Total != 3_000_000*peso || st.Rolling.PctBp != 10000 {
		t.Fatalf("rolling total %d at %d bp", st.Rolling.Total, st.Rolling.PctBp)
	}
	if st.Rolling.Level != Critical || st.Breach != nil || st.YearBreach != "" {
		t.Fatalf("₱3,000,000 exactly does not exceed the threshold: level %s, breach %+v", st.Rolling.Level, st.Breach)
	}
	if st.Rolling.Headroom != 0 {
		t.Errorf("headroom %d; want 0", st.Rolling.Headroom)
	}

	// One centavo more does.
	if _, err := l.Add(Entry{Date: "2026-06-02", Amount: 1}); err != nil {
		t.Fatal(err)
	}
	st = Assess(l, "2026-06-30")
	if st.Rolling.Level != Crossed || st.Breach == nil || st.Breach.Date != "2026-06-02" {
		t.Fatalf("one centavo over should cross on 2 June: level %s, breach %+v", st.Rolling.Level, st.Breach)
	}
	if st.Rolling.Headroom != -1 || st.YearBreach != "2026-06-02" {
		t.Errorf("headroom %d, year breach %q", st.Rolling.Headroom, st.YearBreach)
	}
}

func TestBreachDatesFollowFromTheMonthOfCrossing(t *testing.T) {
	l := elevenMonthsAt280k(t)

	before := Assess(l, "2026-11-14")
	if before.Breach != nil || before.Rolling.Total != 2_800_000*peso || before.Rolling.Level != Near {
		t.Fatalf("the day before: total %d, level %s, breach %+v", before.Rolling.Total, before.Rolling.Level, before.Breach)
	}

	st := Assess(l, "2026-12-08")
	b := st.Breach
	if b == nil {
		t.Fatal("no breach found")
	}
	if b.Date != "2026-11-15" || b.Total != 3_080_000*peso {
		t.Errorf("crossed on %s at %d; want 2026-11-15 at ₱3,080,000", b.Date, b.Total)
	}
	if b.LiableFrom != "2026-12-01" || b.RegisterBy != "2026-12-31" || b.DaysLeft != 23 {
		t.Errorf("liable from %s, register by %s, %d days left; want 1 Dec, 31 Dec, 23", b.LiableFrom, b.RegisterBy, b.DaysLeft)
	}
	if st.Exposure != nil {
		t.Errorf("no sale has been recorded since 1 December, so no exposure: %+v", st.Exposure)
	}
	if len(st.Alerts) == 0 || st.Alerts[0].Level != "red" || !strings.Contains(st.Alerts[0].Text, "31 December 2026") {
		t.Errorf("the first alert should be red and name the register-by date: %+v", st.Alerts)
	}

	// The register-by rule is a setting.
	l.Settings.DeadlineMonthsAfter = 0
	if got := Assess(l, "2026-12-08").Breach; got.RegisterBy != "2026-11-30" || got.DaysLeft != -8 {
		t.Errorf("with 0 months: register by %s, %d days; want 30 Nov, -8", got.RegisterBy, got.DaysLeft)
	}
	l.Settings.DeadlineMonthsAfter = 2
	if got := Assess(l, "2026-12-08").Breach; got.RegisterBy != "2027-01-31" {
		t.Errorf("with 2 months: register by %s; want 31 Jan 2027", got.RegisterBy)
	}
}

// The reason the twelve-month measure exists: a business can cross the line
// across a new year without either calendar year coming near it.
func TestRollingCrossesAcrossTheYearEndWhenNeitherCalendarYearDoes(t *testing.T) {
	var lines []string
	for _, month := range []string{"2025-07", "2025-08", "2025-09", "2025-10", "2025-11", "2025-12", "2026-01", "2026-02", "2026-03", "2026-04", "2026-05"} {
		lines = append(lines, month+"-15 300000")
	}
	st := Assess(ledgerOf(t, lines...), "2026-06-01")
	if st.Year.Total != 1_500_000*peso || st.Year.Level != Clear || st.YearBreach != "" {
		t.Errorf("calendar 2026 is only ₱1.5M: %+v, year breach %q", st.Year, st.YearBreach)
	}
	if st.Breach == nil || st.Breach.Date != "2026-05-15" || st.Breach.Total != 3_300_000*peso {
		t.Fatalf("the twelve months to 15 May 2026 are ₱3.3M: %+v", st.Breach)
	}
	if st.Year.From != "2026-01-01" || st.Rolling.From != "2025-06-02" || st.Rolling.To != "2026-06-01" {
		t.Errorf("windows: year from %s, rolling %s to %s", st.Year.From, st.Rolling.From, st.Rolling.To)
	}
}

func TestASaleLeavesTheWindowOneYearOn(t *testing.T) {
	l := ledgerOf(t, "2025-12-08 1000000")
	if got := Assess(l, "2026-12-07").Rolling.Total; got != 1_000_000*peso {
		t.Errorf("on 7 Dec 2026 a sale of 8 Dec 2025 is still inside: %d", got)
	}
	if got := Assess(l, "2026-12-08").Rolling.Total; got != 0 {
		t.Errorf("on 8 Dec 2026 the window starts 9 Dec 2025: %d", got)
	}
}

func TestExemptSalesAreShownButNotCounted(t *testing.T) {
	l := ledgerOf(t, "2026-02-01 2000000", "2026-03-01 2500000 exempt", "2026-04-01 900000")
	st := Assess(l, "2026-04-30")
	if st.Rolling.Total != 2_900_000*peso || st.Rolling.Exempt != 2_500_000*peso {
		t.Errorf("counted %d, exempt %d", st.Rolling.Total, st.Rolling.Exempt)
	}
	if st.Breach != nil {
		t.Errorf("₱5.4M of sales, but only ₱2.9M counts: %+v", st.Breach)
	}
	if st.Year.Exempt != 2_500_000*peso {
		t.Errorf("year exempt %d", st.Year.Exempt)
	}
	march := st.Months[len(st.Months)-2]
	if march.Month != "2026-03" || march.Exempt != 2_500_000*peso || march.Counted != 0 {
		t.Errorf("March row: %+v", march)
	}
}

func TestReturnsReduceTheTotal(t *testing.T) {
	l := ledgerOf(t, "2026-05-01 3100000", "2026-05-01 -200000")
	st := Assess(l, "2026-05-31")
	if st.Rolling.Total != 2_900_000*peso || st.Breach != nil {
		t.Errorf("a same-day credit note nets off: total %d, breach %+v", st.Rolling.Total, st.Breach)
	}
}

// A return that drops out of the window lifts the total on a day with no
// entry at all. The crossing has to be found on that day.
func TestBreachWhenAReturnLeavesTheWindow(t *testing.T) {
	l := ledgerOf(t, "2025-02-01 -300000", "2025-03-01 3200000")
	if st := Assess(l, "2026-01-31"); st.Breach != nil || st.Rolling.Total != 2_900_000*peso {
		t.Fatalf("until the return leaves, the total is ₱2.9M: %d, %+v", st.Rolling.Total, st.Breach)
	}
	st := Assess(l, "2026-02-15")
	if st.Breach == nil || st.Breach.Date != "2026-02-01" || st.Breach.Total != 3_200_000*peso {
		t.Fatalf("crossing on 1 February 2026 at ₱3.2M: %+v", st.Breach)
	}
}

func TestACrossingStandsEvenAfterTheTotalFallsBack(t *testing.T) {
	l := ledgerOf(t, "2025-01-10 3500000", "2026-06-10 100000")
	st := Assess(l, "2026-06-30")
	if st.Rolling.Level != Clear || st.Rolling.Total != 100_000*peso {
		t.Fatalf("the big sale is out of the window: %+v", st.Rolling)
	}
	if st.Breach == nil || st.Breach.Date != "2025-01-10" {
		t.Fatalf("the January 2025 crossing still stands: %+v", st.Breach)
	}
	if !strings.Contains(st.Alerts[0].Text, "does not undo the crossing") {
		t.Errorf("the alert should say so: %s", st.Alerts[0].Text)
	}
}

func TestLevelsAtTheTierBoundaries(t *testing.T) {
	set := DefaultSettings()
	cases := []struct {
		pesos int64
		want  Level
	}{
		{0, Clear}, {2_099_999, Clear}, {2_100_000, Watch}, {2_549_999, Watch},
		{2_550_000, Near}, {2_849_999, Near}, {2_850_000, Critical}, {3_000_000, Critical},
	}
	for _, c := range cases {
		if got := levelFor(c.pesos*peso, set); got != c.want {
			t.Errorf("₱%d is %s; want %s", c.pesos, got, c.want)
		}
	}
	if got := levelFor(3_000_000*peso+1, set); got != Crossed {
		t.Errorf("a centavo over is %s", got)
	}
	if got := levelFor(-5*peso, set); got != Clear {
		t.Errorf("a negative total is %s", got)
	}
}

func TestExposureCountsSalesFromLiabilityUntilRegistration(t *testing.T) {
	l := elevenMonthsAt280k(t)
	for _, line := range []string{"2026-11-28 50000", "2026-12-05 100000", "2026-12-06 40000 exempt", "2026-12-20 60000"} {
		fields := strings.Fields(line)
		amount, _ := ParsePesos(fields[1])
		entry := Entry{Date: Date(fields[0]), Amount: amount}
		if len(fields) > 2 {
			entry.Class = Exempt
		}
		if _, err := l.Add(entry); err != nil {
			t.Fatal(err)
		}
	}

	e := Assess(l, "2026-12-08").Exposure
	if e == nil {
		t.Fatal("no exposure")
	}
	// Only the ₱100,000 of 5 December: November is before liability, the 6th
	// is exempt, the 20th is after the date asked about.
	if e.From != "2026-12-01" || e.To != "2026-12-08" || e.Sales != 100_000*peso {
		t.Errorf("exposure %+v", e)
	}
	if e.OnTop != 12_000*peso || e.Inclusive != 1071429 {
		t.Errorf("VAT on top %d (want ₱12,000.00), inclusive %d (want ₱10,714.29)", e.OnTop, e.Inclusive)
	}

	// Registering on the 15th stops the clock on the 14th.
	l.Settings.VATRegisteredFrom = "2026-12-15"
	st := Assess(l, "2026-12-31")
	if !st.Registered || st.Exposure == nil || st.Exposure.To != "2026-12-14" || st.Exposure.Sales != 100_000*peso {
		t.Errorf("registered mid-month: %+v, registered %v", st.Exposure, st.Registered)
	}
	if st.Alerts[0].Level != "ok" {
		t.Errorf("once registered the first alert is no longer red: %+v", st.Alerts[0])
	}

	// Registering from the day liability starts leaves nothing exposed.
	l.Settings.VATRegisteredFrom = "2026-12-01"
	if st := Assess(l, "2026-12-31"); st.Exposure != nil {
		t.Errorf("registered on time, yet exposed: %+v", st.Exposure)
	}

	// A registration date still in the future does not count as registered.
	l.Settings.VATRegisteredFrom = "2027-01-01"
	if st := Assess(l, "2026-12-08"); st.Registered || st.Alerts[0].Level != "red" {
		t.Errorf("not yet registered on 8 December: %+v", st.Alerts[0])
	}
}

func TestPaceProjectsTheAverageForward(t *testing.T) {
	l := ledgerOf(t, "2026-09-10 200000", "2026-10-10 300000", "2026-11-10 400000")
	st := Assess(l, "2026-12-08")
	p := st.Pace
	if !p.Available || p.Months != 3 || p.MonthlyAverage != 300_000*peso {
		t.Fatalf("pace %+v", p)
	}
	if p.Next12 != 3_600_000*peso || !p.Next12Over {
		t.Errorf("twelve months at ₱300k is ₱3.6M, over: %+v", p)
	}
	// ₱900k behind, ₱300k a month ahead: ₱3.0M at the end of June 2027 (not
	// over), ₱3.3M at the end of July.
	if p.RollingCross != "2027-07" {
		t.Errorf("rolling crossing %q; want 2027-07", p.RollingCross)
	}
	if p.YearEnd != 1_200_000*peso || p.YearCross != "" {
		t.Errorf("year end %d, year crossing %q", p.YearEnd, p.YearCross)
	}
	if st.Breach != nil {
		t.Errorf("nothing has been crossed yet: %+v", st.Breach)
	}
	var found bool
	for _, alert := range st.Alerts {
		if alert.Level == "amber" && strings.Contains(alert.Title, "July 2027") {
			found = true
		}
	}
	if !found {
		t.Errorf("no alert names July 2027: %+v", st.Alerts)
	}

	// The month still running counts for what it has already reached when
	// that is more than the average.
	if _, err := l.Add(Entry{Date: "2026-12-02", Amount: 900_000 * peso}); err != nil {
		t.Fatal(err)
	}
	p = Assess(l, "2026-12-08").Pace
	if p.YearEnd != 1_800_000*peso || p.RollingCross != "2027-05" {
		t.Errorf("with a ₱900k December: year end %d, crossing %q; want ₱1.8M and 2027-05", p.YearEnd, p.RollingCross)
	}
}

func TestPaceAveragesANewBusinessOverTheMonthsItHasTraded(t *testing.T) {
	l := ledgerOf(t, "2026-11-05 500000")
	p := Assess(l, "2026-12-08").Pace
	if !p.Available || p.Months != 1 || p.MonthlyAverage != 500_000*peso {
		t.Errorf("one complete month at ₱500k, not a third of it: %+v", p)
	}
	// In its first month there is nothing complete to average.
	if p := Assess(l, "2026-11-20").Pace; p.Available {
		t.Errorf("no complete month yet: %+v", p)
	}
	if p := Assess(New(), "2026-11-20").Pace; p.Available {
		t.Errorf("an empty ledger has no pace: %+v", p)
	}
}

func TestPaceYearCrossing(t *testing.T) {
	l := ledgerOf(t, "2026-01-20 500000", "2026-02-20 500000", "2026-03-20 500000", "2026-04-20 500000")
	p := Assess(l, "2026-05-10").Pace
	// ₱2.0M to April, ₱500k a month: ₱3.0M at the end of June, over in July.
	if p.YearCross != "2026-07" || p.RollingCross != "2026-07" || p.YearEnd != 6_000_000*peso {
		t.Errorf("pace %+v", p)
	}
}

func TestEntriesAfterTheAsOfDateAreLeftOut(t *testing.T) {
	l := ledgerOf(t, "2026-01-10 1000000", "2026-08-10 2500000")
	st := Assess(l, "2026-06-30")
	if st.Entries != 1 || st.Later != 1 || st.Rolling.Total != 1_000_000*peso || st.Breach != nil {
		t.Errorf("as of June: %d in, %d later, total %d, breach %+v", st.Entries, st.Later, st.Rolling.Total, st.Breach)
	}
	last := st.Alerts[len(st.Alerts)-1]
	if last.Level != "info" || !strings.Contains(last.Title, "after 30 June 2026") {
		t.Errorf("the later entry should be mentioned: %+v", last)
	}
}

func TestMonthsTableCoversTwelveMonthsWithARunningTotal(t *testing.T) {
	st := Assess(elevenMonthsAt280k(t), "2026-12-08")
	if len(st.Months) != 12 || st.Months[0].Month != "2026-01" || st.Months[11].Month != "2026-12" {
		t.Fatalf("months: %+v", st.Months)
	}
	october, november, december := st.Months[9], st.Months[10], st.Months[11]
	if october.Rolling != 2_800_000*peso || october.Level != Near {
		t.Errorf("October: %+v", october)
	}
	if november.Rolling != 3_080_000*peso || november.Level != Crossed || november.Counted != 280_000*peso {
		t.Errorf("November: %+v", november)
	}
	if december.Counted != 0 || december.Rolling != 3_080_000*peso {
		t.Errorf("December to date: %+v", december)
	}
}

func TestAnEmptyLedgerIsClear(t *testing.T) {
	st := Assess(New(), "2026-12-08")
	if st.Rolling.Level != Clear || st.Breach != nil || st.Exposure != nil || len(st.Alerts) != 1 || st.Alerts[0].Level != "ok" {
		t.Errorf("empty ledger: %+v", st)
	}
}

func TestTierAlertNamesTheHeadroom(t *testing.T) {
	l := ledgerOf(t, "2026-11-10 2620000")
	st := Assess(l, "2026-11-20")
	if st.Rolling.Level != Near || st.Rolling.PctBp != 8733 {
		t.Fatalf("gauge %+v", st.Rolling)
	}
	first := st.Alerts[0]
	if first.Level != "amber" || !strings.Contains(first.Title, "87.33%") || !strings.Contains(first.Text, "₱380,000.00") {
		t.Errorf("alert %+v", first)
	}
}

func TestACustomThresholdMovesEverything(t *testing.T) {
	l := ledgerOf(t, "2026-03-01 1600000")
	l.Settings.Threshold = 1_500_000 * peso
	st := Assess(l, "2026-03-31")
	if st.Breach == nil || st.Rolling.Level != Crossed || st.Threshold != 1_500_000*peso {
		t.Errorf("with the line at ₱1.5M, ₱1.6M is over: %+v", st.Rolling)
	}
}
