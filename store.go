package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/p3m-vat-threshold-gross-receipts-monitor/internal/vatwatch"
)

// Store keeps the ledger in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the owner points
// -data at, so it can live in a folder that is already being backed up. Writes
// go to a temporary file in the same directory and are then renamed over the
// old one, so a crash, a full disk or a closed laptop leaves the previous good
// file intact rather than half of a new one.
type Store struct {
	mu       sync.RWMutex
	path     string
	ledger   *vatwatch.Ledger
	warnings []string
}

// OpenStore loads the data file, or starts an empty ledger if there is not one
// yet. It does not create the file until something is saved, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, ledger: vatwatch.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := vatwatch.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	s.warnings = loaded.Normalise()
	s.ledger = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Warnings lists anything in the data file that could not be kept when it was
// loaded — an entry edited by hand into something that is no longer a sale.
func (s *Store) Warnings() []string { return s.warnings }

// Read runs fn against the ledger under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(l *vatwatch.Ledger)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.ledger)
}

// Write runs fn against a copy of the ledger under a write lock, and keeps the
// copy only if fn succeeds and the file is saved. A rejected edit or a failed
// save leaves both memory and disk exactly as they were.
func (s *Store) Write(fn func(l *vatwatch.Ledger) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft := clone(s.ledger)
	if err := fn(draft); err != nil {
		return err
	}
	if err := save(s.path, draft); err != nil {
		return err
	}
	s.ledger = draft
	return nil
}

func clone(l *vatwatch.Ledger) *vatwatch.Ledger {
	out := *l
	out.Settings.TiersBp = append([]int(nil), l.Settings.TiersBp...)
	out.Entries = append([]vatwatch.Entry(nil), l.Entries...)
	out.Checklist = make(map[string]bool, len(l.Checklist))
	for key, done := range l.Checklist {
		out.Checklist[key] = done
	}
	return &out
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func save(path string, ledger *vatwatch.Ledger) error {
	raw, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the ledger: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The ledger is somebody's sales figures. It is readable by its owner and
	// nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("could not replace %s: %w", path, err)
	}
	return nil
}
