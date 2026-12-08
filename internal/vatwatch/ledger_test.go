package vatwatch

import (
	"strings"
	"testing"
)

func TestAddValidatesNumbersAndSorts(t *testing.T) {
	l := New()
	second, err := l.Add(Entry{Date: "2026-03-10", Amount: 500, Ref: "  SI-002 ", Class: "EXEMPT"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := l.Add(Entry{Date: "1/5/2026", Amount: 900})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != 1 || first.ID != 2 || second.Ref != "SI-002" || second.Class != Exempt {
		t.Errorf("saved %+v and %+v", second, first)
	}
	if first.Date != "2026-01-05" || first.Class != Counted {
		t.Errorf("a month-first date and an empty class should be normalised: %+v", first)
	}
	if l.Entries[0].ID != 2 || l.Entries[1].ID != 1 {
		t.Errorf("entries should be in date order: %+v", l.Entries)
	}

	bad := []Entry{
		{Date: "2026-03-10", Amount: 0},
		{Date: "not a date", Amount: 100},
		{Date: "2026-03-10", Amount: MaxEntryCentavos + 1},
		{Date: "2026-03-10", Amount: -MaxEntryCentavos - 1},
		{Date: "2026-03-10", Amount: 100, Class: "zero-rated"},
		{Date: "2026-03-10", Amount: 100, Note: strings.Repeat("x", 201)},
	}
	for _, entry := range bad {
		if _, err := l.Add(entry); err == nil {
			t.Errorf("Add(%+v) should have been refused", entry)
		}
	}
	if len(l.Entries) != 2 || l.NextID != 3 {
		t.Errorf("refused entries must leave nothing behind: %d entries, next id %d", len(l.Entries), l.NextID)
	}
}

func TestUpdateAndRemove(t *testing.T) {
	l := New()
	a, _ := l.Add(Entry{Date: "2026-01-05", Amount: 100})
	b, _ := l.Add(Entry{Date: "2026-02-05", Amount: 200})

	a.Date, a.Amount = "2026-03-01", 150
	if _, err := l.Update(a); err != nil {
		t.Fatal(err)
	}
	if l.Entries[1].ID != a.ID || l.Entries[1].Amount != 150 {
		t.Errorf("the edited entry should have moved after February: %+v", l.Entries)
	}
	if _, err := l.Update(Entry{ID: 99, Date: "2026-01-01", Amount: 1}); err == nil {
		t.Error("updating an entry that is not there should fail")
	}
	if _, err := l.Update(Entry{ID: a.ID, Date: "2026-01-01", Amount: 0}); err == nil {
		t.Error("an edit is validated like a new entry")
	}
	if !l.Remove(b.ID) || l.Remove(b.ID) || len(l.Entries) != 1 {
		t.Errorf("remove once, and only once: %+v", l.Entries)
	}
}

func TestHasMatchesOnReferenceDateAndAmount(t *testing.T) {
	l := New()
	l.Add(Entry{Date: "2026-01-05", Amount: 100, Ref: "SI-001"})
	l.Add(Entry{Date: "2026-01-05", Amount: 250})
	if !l.Has(Entry{Date: "2026-01-05", Amount: 100, Ref: "SI-001"}) {
		t.Error("the same invoice should be recognised")
	}
	if l.Has(Entry{Date: "2026-01-05", Amount: 101, Ref: "SI-001"}) || l.Has(Entry{Date: "2026-01-06", Amount: 100, Ref: "SI-001"}) {
		t.Error("a different amount or date is a different entry")
	}
	if l.Has(Entry{Date: "2026-01-05", Amount: 250}) {
		t.Error("two cash sales with no reference are never duplicates")
	}
}

func TestSettingsValidate(t *testing.T) {
	good := DefaultSettings()
	good.Business = "  Aling Nena's Eatery "
	good.VATRegisteredFrom = "1/1/2027"
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	if good.Business != "Aling Nena's Eatery" || good.VATRegisteredFrom != "2027-01-01" {
		t.Errorf("not normalised: %+v", good)
	}

	spoil := map[string]func(*Settings){
		"zero threshold":     func(s *Settings) { s.Threshold = 0 },
		"two tiers":          func(s *Settings) { s.TiersBp = []int{7000, 8500} },
		"tiers out of order": func(s *Settings) { s.TiersBp = []int{8500, 7000, 9500} },
		"tier at 100%":       func(s *Settings) { s.TiersBp = []int{7000, 8500, 10000} },
		"equal tiers":        func(s *Settings) { s.TiersBp = []int{7000, 7000, 9500} },
		"zero rate":          func(s *Settings) { s.VATRateBp = 0 },
		"rate typed as 1200": func(s *Settings) { s.VATRateBp = 120000 },
		"pace 0":             func(s *Settings) { s.PaceMonths = 0 },
		"pace 13":            func(s *Settings) { s.PaceMonths = 13 },
		"deadline -1":        func(s *Settings) { s.DeadlineMonthsAfter = -1 },
		"bad date":           func(s *Settings) { s.VATRegisteredFrom = "soon" },
	}
	for name, change := range spoil {
		s := DefaultSettings()
		change(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s should be refused", name)
		}
	}
}

func TestNormaliseRepairsAHandEditedFile(t *testing.T) {
	l := &Ledger{Entries: []Entry{
		{ID: 7, Date: "2026-05-01", Amount: 100},
		{ID: 7, Date: "2026-04-01", Amount: 200}, // duplicate id
		{Date: "2026-03-01", Amount: 300},        // no id
		{ID: 9, Date: "2026-02-30", Amount: 400}, // not a day
		{ID: 3, Date: "2026-01-01", Amount: 0},   // not a sale
	}}
	dropped := l.Normalise()
	if len(dropped) != 2 || len(l.Entries) != 3 {
		t.Fatalf("dropped %v, kept %+v", dropped, l.Entries)
	}
	ids := map[int64]bool{}
	for i, entry := range l.Entries {
		if ids[entry.ID] || entry.ID <= 0 {
			t.Errorf("identifier %d is not unique and positive", entry.ID)
		}
		ids[entry.ID] = true
		if i > 0 && entry.Date < l.Entries[i-1].Date {
			t.Error("entries are not in date order")
		}
		if entry.ID >= l.NextID {
			t.Errorf("next id %d would collide with %d", l.NextID, entry.ID)
		}
	}
	if l.Settings.Threshold != DefaultThresholdCentavos || len(l.Settings.TiersBp) != 3 || l.Settings.VATRateBp != 1200 || l.Checklist == nil {
		t.Errorf("missing settings should take their defaults: %+v", l.Settings)
	}

	// Settings that are present but unusable are reset, and said to be.
	broken := New()
	broken.Settings.Business = "Kept"
	broken.Settings.TiersBp = []int{9000, 8000, 7000}
	if dropped := broken.Normalise(); len(dropped) != 1 || broken.Settings.TiersBp[0] != 7000 || broken.Settings.Business != "Kept" {
		t.Errorf("dropped %v, settings %+v", dropped, broken.Settings)
	}
}

func TestChecklist(t *testing.T) {
	l := New()
	items := l.ChecklistItems()
	if len(items) < 8 {
		t.Fatalf("only %d checklist items", len(items))
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Key == "" || item.Title == "" || item.Detail == "" || seen[item.Key] || item.Done {
			t.Errorf("bad item %+v", item)
		}
		seen[item.Key] = true
		switch item.Basis {
		case "code", "bir":
			if item.Cite == "" {
				t.Errorf("%s claims a rule but cites none", item.Key)
			}
		case "practice":
			if item.Cite != "" {
				t.Errorf("%s is practice yet cites %q", item.Key, item.Cite)
			}
		default:
			t.Errorf("%s has basis %q", item.Key, item.Basis)
		}
	}
	if err := l.SetChecklist("form-1905", true); err != nil {
		t.Fatal(err)
	}
	if err := l.SetChecklist("bribe-the-examiner", true); err == nil {
		t.Error("an unknown key should be refused")
	}
	for _, item := range l.ChecklistItems() {
		if item.Done != (item.Key == "form-1905") {
			t.Errorf("%s done = %v", item.Key, item.Done)
		}
	}
	l.SetChecklist("form-1905", false)
	if len(l.Checklist) != 0 {
		t.Errorf("unticking should clear it: %v", l.Checklist)
	}
	// The shared list must not be changed by ticking one ledger's copy.
	if New().ChecklistItems()[1].Done {
		t.Error("a tick leaked into the shared checklist")
	}
}
