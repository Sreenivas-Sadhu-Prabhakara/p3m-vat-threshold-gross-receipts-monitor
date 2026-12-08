package vatwatch

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Class says whether a sale counts toward the threshold.
type Class string

const (
	// Counted is the ordinary case: a sale that would carry VAT if the seller
	// were VAT-registered. It counts toward the threshold.
	Counted Class = "counted"
	// Exempt is a sale that is VAT-exempt in its own right under another
	// paragraph of section 109(1) — unprocessed agricultural food products,
	// educational services and the like. Section 236(G) leaves these out of
	// the figure tested against the threshold. The owner decides which of
	// their sales are exempt; the tool does not classify anything.
	Exempt Class = "exempt"
)

// ParseClass reads a class as typed or imported. Empty means Counted, because
// leaving a sale out of the threshold figure should be a deliberate act.
func ParseClass(raw string) (Class, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "counted", "count", "taxable", "vatable":
		return Counted, nil
	case "exempt", "vat-exempt", "vat exempt":
		return Exempt, nil
	}
	return "", fmt.Errorf("%q is not a class: use \"counted\" or \"exempt\"", raw)
}

// Entry is one dated amount: a single invoice, a day's takings or a month's
// total, whichever the owner keeps. A negative amount is a sales return or a
// credit note and reduces the total it is dated in.
type Entry struct {
	ID     int64  `json:"id"`
	Date   Date   `json:"date"`
	Amount int64  `json:"amountCentavos"`
	Class  Class  `json:"class"`
	Ref    string `json:"ref"`
	Note   string `json:"note"`
	Source string `json:"source"`
}

const maxTextLen = 200

func (e *Entry) clean() error {
	date, err := ParseDate(string(e.Date))
	if err != nil {
		return err
	}
	e.Date = date
	if e.Amount == 0 {
		return errors.New("the amount is nought; there is nothing to record")
	}
	if e.Amount > MaxEntryCentavos || e.Amount < -MaxEntryCentavos {
		return errors.New("the amount is larger than this tool accepts for one entry")
	}
	class, err := ParseClass(string(e.Class))
	if err != nil {
		return err
	}
	e.Class = class
	for _, text := range []*string{&e.Ref, &e.Note, &e.Source} {
		*text = strings.TrimSpace(*text)
		if len(*text) > maxTextLen {
			return fmt.Errorf("a reference, note or source is limited to %d characters", maxTextLen)
		}
	}
	return nil
}

// Settings are the figures the tool works from. Every one of them is the
// owner's to change, because every one of them is a rule that can be amended.
type Settings struct {
	Business string `json:"business"`
	// Threshold is the line itself, in centavos.
	Threshold int64 `json:"thresholdCentavos"`
	// TiersBp are the three alert levels, as shares of the threshold in basis
	// points, ascending. They are this tool's convention, not a rule.
	TiersBp []int `json:"tiersBp"`
	// VATRateBp prices the exposure estimate.
	VATRateBp int `json:"vatRateBp"`
	// PaceMonths is how many recent complete months the projection averages.
	PaceMonths int `json:"paceMonths"`
	// DeadlineMonthsAfter places the register-by date at the end of the Nth
	// month after the month the threshold was crossed.
	DeadlineMonthsAfter int `json:"deadlineMonthsAfter"`
	// VATRegisteredFrom is the effective date of VAT registration once the
	// owner has one. Empty means still non-VAT.
	VATRegisteredFrom Date `json:"vatRegisteredFrom"`
}

// Defaults. The threshold and the rate are stated in the Tax Code; the rest
// are conventions. All are overridable and labelled so in the interface.
const (
	DefaultThresholdCentavos   int64 = 3_000_000_00
	DefaultVATRateBp                 = 1200
	DefaultPaceMonths                = 3
	DefaultDeadlineMonthsAfter       = 1
)

// DefaultTiersBp are 70, 85 and 95 per cent of the threshold.
func DefaultTiersBp() []int { return []int{7000, 8500, 9500} }

// DefaultSettings is what a new ledger starts with.
func DefaultSettings() Settings {
	return Settings{
		Threshold:           DefaultThresholdCentavos,
		TiersBp:             DefaultTiersBp(),
		VATRateBp:           DefaultVATRateBp,
		PaceMonths:          DefaultPaceMonths,
		DeadlineMonthsAfter: DefaultDeadlineMonthsAfter,
	}
}

// Validate refuses settings the arithmetic cannot use, and trims the text.
func (s *Settings) Validate() error {
	s.Business = strings.TrimSpace(s.Business)
	if len(s.Business) > maxTextLen {
		return fmt.Errorf("the business name is limited to %d characters", maxTextLen)
	}
	if s.Threshold <= 0 || s.Threshold > MaxEntryCentavos {
		return errors.New("the threshold must be an amount above nought")
	}
	if len(s.TiersBp) != 3 {
		return errors.New("there are three alert levels; give all three")
	}
	previous := 0
	for _, tier := range s.TiersBp {
		if tier <= previous || tier >= 10_000 {
			return errors.New("the alert levels must rise, each above the last and all below 100 per cent")
		}
		previous = tier
	}
	if s.VATRateBp <= 0 || s.VATRateBp > 5000 {
		return errors.New("the VAT rate must be above nought and no more than 50 per cent")
	}
	if s.PaceMonths < 1 || s.PaceMonths > 12 {
		return errors.New("the pace is averaged over 1 to 12 months")
	}
	if s.DeadlineMonthsAfter < 0 || s.DeadlineMonthsAfter > 6 {
		return errors.New("the register-by date is set 0 to 6 months after the month of crossing")
	}
	if s.VATRegisteredFrom != "" {
		date, err := ParseDate(string(s.VATRegisteredFrom))
		if err != nil {
			return fmt.Errorf("VAT registration date: %w", err)
		}
		s.VATRegisteredFrom = date
	}
	return nil
}

// Ledger is everything the tool stores.
type Ledger struct {
	Settings  Settings        `json:"settings"`
	Entries   []Entry         `json:"entries"`
	Checklist map[string]bool `json:"checklist"`
	NextID    int64           `json:"nextId"`
}

// New is an empty ledger with the default settings.
func New() *Ledger {
	return &Ledger{Settings: DefaultSettings(), Entries: []Entry{}, Checklist: map[string]bool{}, NextID: 1}
}

// Normalise repairs a ledger read from a file that was edited by hand or
// written by an older version: missing settings take their defaults, entries
// that no longer validate are dropped and reported, identifiers are made
// unique, and the entries are put in date order.
func (l *Ledger) Normalise() (dropped []string) {
	defaults := DefaultSettings()
	if l.Settings.Threshold <= 0 {
		l.Settings.Threshold = defaults.Threshold
	}
	if len(l.Settings.TiersBp) != 3 {
		l.Settings.TiersBp = defaults.TiersBp
	}
	if l.Settings.VATRateBp <= 0 {
		l.Settings.VATRateBp = defaults.VATRateBp
	}
	if l.Settings.PaceMonths <= 0 {
		l.Settings.PaceMonths = defaults.PaceMonths
	}
	if err := l.Settings.Validate(); err != nil {
		dropped = append(dropped, "settings reset to defaults: "+err.Error())
		business := l.Settings.Business
		l.Settings = defaults
		if len(business) <= maxTextLen {
			l.Settings.Business = business
		}
	}
	if l.Checklist == nil {
		l.Checklist = map[string]bool{}
	}

	kept := make([]Entry, 0, len(l.Entries))
	seen := map[int64]bool{}
	for i, entry := range l.Entries {
		if err := entry.clean(); err != nil {
			dropped = append(dropped, fmt.Sprintf("entry %d dropped: %v", i+1, err))
			continue
		}
		if entry.ID <= 0 || seen[entry.ID] {
			entry.ID = 0 // numbered below, once the highest real one is known
		} else {
			seen[entry.ID] = true
			if entry.ID >= l.NextID {
				l.NextID = entry.ID + 1
			}
		}
		kept = append(kept, entry)
	}
	if l.NextID <= 0 {
		l.NextID = 1
	}
	for i := range kept {
		if kept[i].ID == 0 {
			kept[i].ID = l.NextID
			l.NextID++
		}
	}
	l.Entries = kept
	l.sort()
	return dropped
}

func (l *Ledger) sort() {
	sort.SliceStable(l.Entries, func(a, b int) bool {
		if l.Entries[a].Date != l.Entries[b].Date {
			return l.Entries[a].Date < l.Entries[b].Date
		}
		return l.Entries[a].ID < l.Entries[b].ID
	})
}

// Add validates an entry, numbers it and files it in date order.
func (l *Ledger) Add(entry Entry) (Entry, error) {
	if err := entry.clean(); err != nil {
		return Entry{}, err
	}
	entry.ID = l.NextID
	l.NextID++
	l.Entries = append(l.Entries, entry)
	l.sort()
	return entry, nil
}

// Update replaces the entry with the same identifier.
func (l *Ledger) Update(entry Entry) (Entry, error) {
	if err := entry.clean(); err != nil {
		return Entry{}, err
	}
	for i := range l.Entries {
		if l.Entries[i].ID == entry.ID {
			l.Entries[i] = entry
			l.sort()
			return entry, nil
		}
	}
	return Entry{}, fmt.Errorf("there is no entry numbered %d", entry.ID)
}

// Remove deletes an entry and says whether it was there.
func (l *Ledger) Remove(id int64) bool {
	for i := range l.Entries {
		if l.Entries[i].ID == id {
			l.Entries = append(l.Entries[:i], l.Entries[i+1:]...)
			return true
		}
	}
	return false
}

// Has reports whether an entry with the same date, amount and reference is
// already filed. It is how a re-imported spreadsheet avoids doubling the
// ledger; rows without a reference are never treated as duplicates, because
// two cash sales of the same amount on the same day are ordinary.
func (l *Ledger) Has(entry Entry) bool {
	if entry.Ref == "" {
		return false
	}
	for _, existing := range l.Entries {
		if existing.Ref == entry.Ref && existing.Date == entry.Date && existing.Amount == entry.Amount {
			return true
		}
	}
	return false
}

// SetChecklist ticks or unticks one item of the shift-to-VAT checklist.
func (l *Ledger) SetChecklist(key string, done bool) error {
	if !isChecklistKey(key) {
		return fmt.Errorf("%q is not an item on the checklist", key)
	}
	if done {
		l.Checklist[key] = true
	} else {
		delete(l.Checklist, key)
	}
	return nil
}
