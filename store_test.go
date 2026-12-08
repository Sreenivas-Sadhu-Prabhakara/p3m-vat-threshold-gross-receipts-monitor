package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/p3m-vat-threshold-gross-receipts-monitor/internal/vatwatch"
)

func TestStoreCreatesNothingUntilSomethingIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "ledger-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening the store should not create the file: %v", err)
	}
	if err := store.Write(func(l *vatwatch.Ledger) error {
		_, err := l.Add(vatwatch.Entry{Date: "2026-01-05", Amount: 123450, Ref: "SI-1"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the data file is %v; want owner-only 0600", info.Mode().Perm())
	}
	leftovers, _ := filepath.Glob(path + ".tmp-*")
	if len(leftovers) != 0 {
		t.Errorf("temporary files left behind: %v", leftovers)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 1 || l.Entries[0].Amount != 123450 || l.Entries[0].Ref != "SI-1" || l.NextID != 2 {
			t.Errorf("reloaded %+v, next id %d", l.Entries, l.NextID)
		}
		if l.Settings.Threshold != vatwatch.DefaultThresholdCentavos {
			t.Errorf("settings not reloaded: %+v", l.Settings)
		}
	})
}

func TestARejectedWriteChangesNeitherMemoryNorDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger-data.json")
	store, _ := OpenStore(path)
	store.Write(func(l *vatwatch.Ledger) error {
		_, err := l.Add(vatwatch.Entry{Date: "2026-01-05", Amount: 100})
		return err
	})
	before, _ := os.ReadFile(path)

	err := store.Write(func(l *vatwatch.Ledger) error {
		l.Entries = nil // half-done damage
		l.Settings.Threshold = 1
		l.Checklist["form-1905"] = true
		return errors.New("changed my mind")
	})
	if err == nil {
		t.Fatal("the error should come back")
	}
	store.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 1 || l.Settings.Threshold != vatwatch.DefaultThresholdCentavos || len(l.Checklist) != 0 {
			t.Errorf("a failed write leaked into memory: %+v", l)
		}
	})
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a failed write changed the file")
	}
}

func TestAFailedSaveKeepsTheOldLedger(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger-data.json")
	store, _ := OpenStore(path)
	// Put a directory where the data file should go, so the rename fails.
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := store.Write(func(l *vatwatch.Ledger) error {
		_, err := l.Add(vatwatch.Entry{Date: "2026-01-05", Amount: 100})
		return err
	})
	if err == nil {
		t.Fatal("saving over a directory should fail")
	}
	store.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 0 {
			t.Errorf("memory ran ahead of the disk: %+v", l.Entries)
		}
	})
}

func TestOpenStoreRefusesBrokenJSONAndReportsRepairs(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.json")
	os.WriteFile(broken, []byte("{not json"), 0o600)
	if _, err := OpenStore(broken); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("broken JSON should be refused, not silently replaced: %v", err)
	}

	empty := filepath.Join(dir, "empty.json")
	os.WriteFile(empty, nil, 0o600)
	if _, err := OpenStore(empty); err != nil {
		t.Errorf("an empty file is an empty ledger: %v", err)
	}

	edited := filepath.Join(dir, "edited.json")
	os.WriteFile(edited, []byte(`{"entries":[{"id":1,"date":"2026-02-30","amountCentavos":5},{"id":2,"date":"2026-02-03","amountCentavos":700}]}`), 0o600)
	store, err := OpenStore(edited)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Warnings()) != 1 {
		t.Errorf("the impossible date should be reported: %v", store.Warnings())
	}
	store.Read(func(l *vatwatch.Ledger) {
		if len(l.Entries) != 1 || l.Entries[0].Amount != 700 {
			t.Errorf("kept %+v", l.Entries)
		}
	})
}
