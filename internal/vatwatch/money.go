// Package vatwatch is the whole of the tool's reasoning: a ledger of dated
// sales, the two measures of it that the Philippine VAT threshold is tested
// against, the date the line was crossed, a pace projection, and the checklist
// for moving from non-VAT to VAT. It reads no clock, no file and no network;
// every function is given the date it is asked about.
//
// Money is int64 centavos throughout. No amount is ever held in a float.
package vatwatch

import (
	"errors"
	"fmt"
	"strings"
)

// MaxEntryCentavos caps a single entry at one billion pesos. A business being
// watched against a three-million-peso line has no such invoice; the cap exists
// so that a slipped decimal point is refused and sums cannot overflow.
const MaxEntryCentavos int64 = 1_000_000_000_00

// ParsePesos reads an amount as a person types it or a spreadsheet exports it:
// "1234.5", "1,234.50", "₱1,234.50", "PHP 1234", "-250.00", "(250.00)". It
// returns centavos. More than two decimal places is refused rather than
// rounded, because a rounded receipt is a different receipt.
func ParsePesos(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("the amount is empty")
	}
	negative := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		negative = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if strings.HasPrefix(s, "-") {
		negative = !negative
		s = strings.TrimSpace(s[1:])
	}
	for _, prefix := range []string{"₱", "PHP", "Php", "php", "P"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			break
		}
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, " ", "")

	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if hasPoint && len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places; enter pesos and centavos", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	var centavos int64
	for _, digit := range whole + frac {
		if digit < '0' || digit > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		centavos = centavos*10 + int64(digit-'0')
		if centavos > MaxEntryCentavos {
			return 0, fmt.Errorf("%q is larger than this tool accepts for one entry", raw)
		}
	}
	if negative {
		centavos = -centavos
	}
	return centavos, nil
}

// PlainPesos writes centavos as a bare decimal, "1234567.89", the form a
// spreadsheet reads back as a number.
func PlainPesos(centavos int64) string {
	sign := ""
	if centavos < 0 {
		sign = "-"
		centavos = -centavos
	}
	return fmt.Sprintf("%s%d.%02d", sign, centavos/100, centavos%100)
}

// FormatPesos writes centavos for a person to read: "₱1,234,567.89".
func FormatPesos(centavos int64) string {
	sign := ""
	if centavos < 0 {
		sign = "-"
		centavos = -centavos
	}
	digits := fmt.Sprintf("%d", centavos/100)
	var grouped strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(digit)
	}
	return fmt.Sprintf("%s₱%s.%02d", sign, grouped.String(), centavos%100)
}

// MulBp is amount × basis points ÷ 10,000, rounded half away from zero.
// 1,200 basis points is 12 per cent.
func MulBp(amount int64, bp int) int64 {
	return divRound(amount*int64(bp), 10_000)
}

// divRound is integer division rounded half away from zero. d must be positive.
func divRound(n, d int64) int64 {
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

// PctBp is value as a share of threshold in basis points, rounded down, so a
// gauge never reads 100 per cent a centavo before the line. A net-negative
// total reads as nought.
func PctBp(value, threshold int64) int64 {
	if value <= 0 || threshold <= 0 {
		return 0
	}
	return value * 10_000 / threshold
}
