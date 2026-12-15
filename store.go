package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/fabric-bolt-thaan-barcode-remnant-length/internal/bolts"
)

// Store keeps the register in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the owner points
// -data at, so it can live in a folder that is already being backed up or on a
// pen drive that goes home at night. Writes go to a temporary file in the same
// directory and are then renamed over the old one, so a crash, a full disk or
// a closed laptop leaves the previous good file intact rather than half of a
// new one.
//
// The file holds ENTRIES. It does not hold a remaining length for any bolt,
// because there is no such stored thing — see internal/bolts/register.go.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *bolts.Register
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. It does not create the file until something is saved, so running
// the tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: bolts.New()}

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
	loaded := bolts.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		// A register that will not parse is never started over silently: the
		// file is the shop's record of what was cut, and losing it to a stray
		// character is not an outcome this tool will produce.
		return nil, fmt.Errorf("the data file %s is not valid JSON and has NOT been touched — move it aside and look at it before running this again: %w", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock.
func (s *Store) Read(fn func(r *bolts.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against the register under a write lock and saves the file if
// fn succeeds. Nothing is saved if fn fails, and the domain validates every
// entry before it is appended, so a rejected entry leaves memory untouched
// too.
func (s *Store) Write(fn func(r *bolts.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.register); err != nil {
		return err
	}
	return s.save()
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	name := tmp.Name()
	defer os.Remove(name)

	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", name, err)
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return fmt.Errorf("could not set permissions on %s: %w", name, err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
