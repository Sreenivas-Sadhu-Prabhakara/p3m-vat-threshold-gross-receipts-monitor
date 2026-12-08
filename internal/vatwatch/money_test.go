package vatwatch

import "testing"

func TestParsePesos(t *testing.T) {
	good := map[string]int64{
		"1234.5":        123450,
		"1,234.50":      123450,
		"₱1,234.50":     123450,
		"PHP 1234":      123400,
		"Php1,000,000":  100000000,
		"P 250":         25000,
		"0.05":          5,
		".5":            50,
		"3000000":       300000000,
		" 3,000,000.00": 300000000,
		"-250.00":       -25000,
		"(250.00)":      -25000,
		"-₱1.01":        -101,
		"1000000000":    MaxEntryCentavos,
	}
	for raw, want := range good {
		got, err := ParsePesos(raw)
		if err != nil || got != want {
			t.Errorf("ParsePesos(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	bad := []string{"", "  ", "abc", "12.345", "1.2.3", "₱", "-", "12e3", "1000000000.01", "１２"}
	for _, raw := range bad {
		if got, err := ParsePesos(raw); err == nil {
			t.Errorf("ParsePesos(%q) = %d; want an error", raw, got)
		}
	}
}

func TestFormatAndPlainPesos(t *testing.T) {
	cases := []struct {
		centavos    int64
		long, plain string
	}{
		{0, "₱0.00", "0.00"},
		{5, "₱0.05", "0.05"},
		{123450, "₱1,234.50", "1234.50"},
		{300000000, "₱3,000,000.00", "3000000.00"},
		{99999999, "₱999,999.99", "999999.99"},
		{-25001, "-₱250.01", "-250.01"},
	}
	for _, c := range cases {
		if got := FormatPesos(c.centavos); got != c.long {
			t.Errorf("FormatPesos(%d) = %q; want %q", c.centavos, got, c.long)
		}
		if got := PlainPesos(c.centavos); got != c.plain {
			t.Errorf("PlainPesos(%d) = %q; want %q", c.centavos, got, c.plain)
		}
		// What the tool writes it must read back unchanged.
		if back, err := ParsePesos(PlainPesos(c.centavos)); err != nil || back != c.centavos {
			t.Errorf("round trip of %d gave %d, %v", c.centavos, back, err)
		}
	}
}

func TestMulBpRoundsHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		amount int64
		bp     int
		want   int64
	}{
		{10000000, 1200, 1200000}, // 12% of ₱100,000 is ₱12,000
		{1, 5000, 1},              // half a centavo rounds up
		{-1, 5000, -1},            // and away from zero when negative
		{104, 1200, 12},           // 12.48 → 12
		{105, 1200, 13},           // 12.60 → 13
		{0, 1200, 0},
	}
	for _, c := range cases {
		if got := MulBp(c.amount, c.bp); got != c.want {
			t.Errorf("MulBp(%d, %d) = %d; want %d", c.amount, c.bp, got, c.want)
		}
	}
}

func TestPctBpRoundsDownAndNeverGoesNegative(t *testing.T) {
	threshold := DefaultThresholdCentavos
	if got := PctBp(threshold-1, threshold); got != 9999 {
		t.Errorf("one centavo short reads %d bp; want 9999, never a premature 100%%", got)
	}
	if got := PctBp(threshold, threshold); got != 10000 {
		t.Errorf("at the threshold = %d bp; want 10000", got)
	}
	if got := PctBp(-500, threshold); got != 0 {
		t.Errorf("a net-negative total reads %d bp; want 0", got)
	}
	if got := PctBp(262000000, threshold); got != 8733 {
		t.Errorf("₱2.62M of ₱3M = %d bp; want 8733", got)
	}
}
