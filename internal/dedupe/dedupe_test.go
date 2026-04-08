package dedupe

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStore_AddHasPrune(t *testing.T) {
	dir := t.TempDir()
	s := New(filepath.Join(dir, "dedupe.jsonl"), 24*time.Hour)

	has, err := s.Has("k1")
	if err != nil {
		t.Fatal(err)
	}
	if has {
		t.Fatal("should not have k1")
	}
	if err := s.Add("k1"); err != nil {
		t.Fatal(err)
	}
	has, _ = s.Has("k1")
	if !has {
		t.Fatal("should have k1")
	}

	// Prune with a tiny retention removes everything.
	s.MaxAge = time.Nanosecond
	time.Sleep(2 * time.Millisecond)
	removed, err := s.Prune()
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d", removed)
	}
}

func TestKey_FallbackUsedWhenNoMessageID(t *testing.T) {
	k, fb := Key("", "subj", "body", "from", "date")
	if !fb {
		t.Fatal("expected fallback")
	}
	if len(k) < 8 {
		t.Fatalf("key=%q", k)
	}
	k2, fb2 := Key("<id@x>", "", "", "", "")
	if fb2 {
		t.Fatal("should not fallback when message-id present")
	}
	if k2 != "<id@x>" {
		t.Fatalf("k2=%q", k2)
	}
}
