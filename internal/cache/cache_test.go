package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveAndLoadUpdatesPendingFile(t *testing.T) {
	store := &Store{Dir: t.TempDir()}

	snap := Snapshot{
		CheckedAt: time.Now().UTC().Truncate(time.Second),
		Results: []ToolResult{
			{Name: "dotfiles", Status: StatusUpdateAvailable, Detail: "2 commits behind"},
			{Name: "grove", Status: StatusUpToDate},
			{Name: "docent", Status: StatusUpdateAvailable, Detail: "v0.2.0 -> v0.3.0"},
		},
	}
	if err := store.Save(snap); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Verify pending file contains only tools with updates available.
	pending, err := os.ReadFile(store.PendingPath())
	if err != nil {
		t.Fatalf("read pending: %v", err)
	}
	if got, want := string(pending), "dotfiles, docent\n"; got != want {
		t.Fatalf("pending = %q, want %q", got, want)
	}

	// Verify round-trip load and freshness.
	loaded, ok, err := store.Load()
	if err != nil || !ok {
		t.Fatalf("Load failed: ok=%v err=%v", ok, err)
	}
	if len(loaded.Results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(loaded.Results))
	}
	if !store.IsFresh(time.Hour) {
		t.Fatalf("expected cache to be fresh")
	}

	// Saving an all-up-to-date snapshot should remove the pending file.
	snap.Results = []ToolResult{{Name: "grove", Status: StatusUpToDate}}
	if err := store.Save(snap); err != nil {
		t.Fatalf("Save clear failed: %v", err)
	}
	if _, err := os.Stat(store.PendingPath()); !os.IsNotExist(err) {
		t.Fatalf("expected pending file to be removed, err=%v", err)
	}
}

func TestTryLockContentionAndStaleCleanup(t *testing.T) {
	store := &Store{Dir: t.TempDir()}

	release, ok, err := store.TryLock()
	if err != nil || !ok {
		t.Fatalf("first TryLock failed: ok=%v err=%v", ok, err)
	}

	// Second caller should observe the live lock and back off.
	if _, ok2, err2 := store.TryLock(); err2 != nil || ok2 {
		t.Fatalf("expected lock contention, got ok=%v err=%v", ok2, err2)
	}
	release()

	// Write a stale PID (99999999) and verify TryLock recovers it.
	lockPath := filepath.Join(store.Dir, "check.lock")
	if err := os.WriteFile(lockPath, []byte("99999999\n"), 0o644); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}
	release2, ok3, err3 := store.TryLock()
	if err3 != nil || !ok3 {
		t.Fatalf("expected stale lock recovery, got ok=%v err=%v", ok3, err3)
	}
	release2()
}
