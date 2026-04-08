package spool

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Spool manages incoming/processing/failed directories on the filesystem.
type Spool struct {
	IncomingDir   string
	ProcessingDir string
	FailedDir     string
}

func New(incoming, processing, failed string) *Spool {
	return &Spool{IncomingDir: incoming, ProcessingDir: processing, FailedDir: failed}
}

// EnsureDirs creates spool directories with mode 0700.
func (s *Spool) EnsureDirs() error {
	for _, d := range []string{s.IncomingDir, s.ProcessingDir, s.FailedDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
		// Best effort: tighten permissions if pre-existing.
		_ = os.Chmod(d, 0o700)
	}
	return nil
}

// SaveIncoming writes raw email bytes to the incoming dir as a .eml file (mode 0600).
// It uses an atomic rename via a tmp file in the same directory.
func (s *Spool) SaveIncoming(raw []byte) (string, error) {
	if err := s.EnsureDirs(); err != nil {
		return "", err
	}
	name := newName()
	finalPath := filepath.Join(s.IncomingDir, name)
	tmpPath := finalPath + ".tmp"

	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("create tmp: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("write tmp: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("sync tmp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("close tmp: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("rename: %w", err)
	}
	return finalPath, nil
}

// MoveTo moves a spool file into the named directory (incoming/processing/failed).
func (s *Spool) MoveTo(srcPath, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(destDir, filepath.Base(srcPath))
	if err := os.Rename(srcPath, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// Delete removes a spool file. Missing files are ignored.
func (s *Spool) Delete(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ListFailed returns failed-spool files sorted by mtime ascending (oldest first).
func (s *Spool) ListFailed() ([]string, error) {
	entries, err := os.ReadDir(s.FailedDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type item struct {
		path  string
		mtime time.Time
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{
			path:  filepath.Join(s.FailedDir, e.Name()),
			mtime: info.ModTime(),
		})
	}
	// simple insertion sort, n is tiny
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1].mtime.After(items[j].mtime); j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.path
	}
	return out, nil
}

// CleanFailedOlderThan deletes failed spool files older than retention.
func (s *Spool) CleanFailedOlderThan(d time.Duration) (int, error) {
	entries, err := os.ReadDir(s.FailedDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	cutoff := time.Now().Add(-d)
	removed := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(s.FailedDir, e.Name())); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}

func newName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%d_%s.eml", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}
