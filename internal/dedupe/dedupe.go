package dedupe

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Store is an append-only JSONL dedupe store with flock-based exclusion.
type Store struct {
	Path   string
	MaxAge time.Duration
}

func New(path string, maxAge time.Duration) *Store {
	return &Store{Path: path, MaxAge: maxAge}
}

// Entry is one line in the dedupe.jsonl file.
type Entry struct {
	Key string    `json:"key"`
	At  time.Time `json:"at"`
}

// Key returns the dedupe key for the parsed mail. If messageID is non-empty
// it is used as-is; otherwise a SHA-256 of (subject|normBody|from|date) is
// returned.
func Key(messageID, subject, normBody, from, date string) (key string, fallbackUsed bool) {
	if strings.TrimSpace(messageID) != "" {
		return strings.TrimSpace(messageID), false
	}
	h := sha256.New()
	h.Write([]byte(subject))
	h.Write([]byte{0})
	h.Write([]byte(normBody))
	h.Write([]byte{0})
	h.Write([]byte(from))
	h.Write([]byte{0})
	h.Write([]byte(date))
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), true
}

// withLock opens the dedupe file with an exclusive flock and runs fn with the
// open file. The file is created with mode 0600 if missing.
func (s *Store) withLock(fn func(f *os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.Path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("flock: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn(f)
}

// Has reports whether key has been registered (and is still within retention).
// As a side effect, expired entries are pruned during this read.
func (s *Store) Has(key string) (bool, error) {
	found := false
	err := s.withLock(func(f *os.File) error {
		entries, err := s.readAll(f)
		if err != nil {
			return err
		}
		cutoff := time.Now().Add(-s.MaxAge)
		for _, e := range entries {
			if e.At.Before(cutoff) {
				continue
			}
			if e.Key == key {
				found = true
				return nil
			}
		}
		return nil
	})
	return found, err
}

// Add appends a new dedupe entry. It is safe to call even if the key already
// exists; duplicates are tolerated and only inflate the file slightly.
func (s *Store) Add(key string) error {
	return s.withLock(func(f *os.File) error {
		if _, err := f.Seek(0, 2); err != nil {
			return err
		}
		e := Entry{Key: key, At: time.Now().UTC()}
		b, err := json.Marshal(e)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		_, err = f.Write(b)
		return err
	})
}

// Prune removes expired entries by rewriting the file in place.
func (s *Store) Prune() (removed int, err error) {
	err = s.withLock(func(f *os.File) error {
		entries, err := s.readAll(f)
		if err != nil {
			return err
		}
		cutoff := time.Now().Add(-s.MaxAge)
		kept := entries[:0]
		for _, e := range entries {
			if e.At.Before(cutoff) {
				removed++
				continue
			}
			kept = append(kept, e)
		}
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.Seek(0, 0); err != nil {
			return err
		}
		w := bufio.NewWriter(f)
		for _, e := range kept {
			b, err := json.Marshal(e)
			if err != nil {
				return err
			}
			b = append(b, '\n')
			if _, err := w.Write(b); err != nil {
				return err
			}
		}
		return w.Flush()
	})
	return
}

// readAll returns every entry in the file as-is (no expiry filtering).
func (s *Store) readAll(f *os.File) ([]Entry, error) {
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, sc.Err()
}
