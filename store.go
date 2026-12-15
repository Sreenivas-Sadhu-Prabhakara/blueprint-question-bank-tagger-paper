package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/blueprint-question-bank-tagger-paper/internal/qbank"
)

// Store keeps the question bank in memory and on disk in one plain JSON file.
//
// The file is the centre's question bank: the thing it has spent years
// building and the reason this tool exists. It is written atomically — to a
// temporary file in the same directory, then renamed over the old one — so an
// interrupted write leaves the previous good file rather than half of a new
// one, and with owner-only permissions, because a question bank with its
// answer keys in it is not a file to leave world-readable.
type Store struct {
	mu   sync.RWMutex
	path string
	bank *qbank.Bank
}

// OpenStore loads the data file, or starts an empty bank if there is not one
// yet. It does not create the file until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, bank: qbank.New()}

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
	loaded := qbank.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		// A bank that will not parse must stop the tool, not be replaced by an
		// empty one: starting fresh over somebody's question bank would
		// destroy it on the next save.
		return nil, fmt.Errorf("the data file %s is not valid JSON, so this tool will not start rather than risk overwriting it: %w", absolute, err)
	}
	loaded.Normalise()
	s.bank = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the operator always knows which bank they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the bank under a read lock.
func (s *Store) Read(fn func(b *qbank.Bank)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.bank)
}

// Write runs fn against the bank under a write lock and saves the file if fn
// succeeds. Nothing is saved if fn fails.
//
// A failed edit can still have changed the bank in memory — qbank validates
// before it touches a row, but a multi-step import does not — so on failure
// the in-memory bank is reloaded from disk rather than left as it is.
func (s *Store) Write(fn func(b *qbank.Bank) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.bank); err != nil {
		s.reload()
		return err
	}
	return s.save()
}

// reload drops the in-memory bank and reads the file again, used after a
// failed write so a partly-applied change cannot be saved by the next one.
func (s *Store) reload() {
	raw, err := os.ReadFile(s.path)
	if err != nil || len(raw) == 0 {
		return
	}
	fresh := qbank.New()
	if err := json.Unmarshal(raw, fresh); err != nil {
		return
	}
	fresh.Normalise()
	s.bank = fresh
}

// save writes the data file atomically.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.bank, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the bank: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The bank and its answer keys belong to the centre and to nobody else on
	// the machine.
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
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
