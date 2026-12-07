// Package cache persists check results and coordinates background check locking.
package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	StatusUpToDate        = "up_to_date"
	StatusUpdateAvailable = "update_available"
	StatusSkipped         = "skipped"
	StatusError           = "error"
)

// ToolResult holds the cached check outcome for a single tool.
type ToolResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Snapshot is the full state written to status.json after a check run.
type Snapshot struct {
	CheckedAt time.Time    `json:"checked_at"`
	Results   []ToolResult `json:"results"`
}

// Store manages the cache directory files (status.json, pending, check.lock).
type Store struct {
	Dir string
}

// DefaultDir returns ${XDG_CACHE_HOME:-$HOME/.cache}/sup.
func DefaultDir() (string, error) {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "sup"), nil
}

// Default opens a Store at the default cache directory.
func Default() (*Store, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

// StatusPath returns the path to status.json.
func (s *Store) StatusPath() string {
	return filepath.Join(s.Dir, "status.json")
}

// PendingPath returns the path to the plain-text pending file read by shell hooks.
func (s *Store) PendingPath() string {
	return filepath.Join(s.Dir, "pending")
}

// Load reads the last saved Snapshot. Returns (zero, false, nil) if none exists.
func (s *Store) Load() (Snapshot, bool, error) {
	data, err := os.ReadFile(s.StatusPath())
	if err != nil {
		if os.IsNotExist(err) {
			return Snapshot{}, false, nil
		}
		return Snapshot{}, false, fmt.Errorf("read cache: %w", err)
	}

	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, false, fmt.Errorf("parse cache: %w", err)
	}
	return snap, true, nil
}

// IsFresh reports whether a cached Snapshot exists and is newer than maxAge.
func (s *Store) IsFresh(maxAge time.Duration) bool {
	info, err := os.Stat(s.StatusPath())
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) < maxAge
}

// Save atomically writes status.json and updates (or clears) the pending file.
func (s *Store) Save(snap Snapshot) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}

	// Write status.json atomically via a temp file in the same directory.
	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encode cache: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := writeAtomic(s.StatusPath(), encoded); err != nil {
		return err
	}

	// Collect pending tool names for the zero-latency shell hook.
	var pending []string
	for _, r := range snap.Results {
		if r.Status == StatusUpdateAvailable {
			pending = append(pending, r.Name)
		}
	}

	// Remove the pending file when nothing needs updating, otherwise write one line.
	if len(pending) == 0 {
		if err := os.Remove(s.PendingPath()); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("clear pending file: %w", err)
		}
		return nil
	}
	line := []byte(strings.Join(pending, ", ") + "\n")
	return writeAtomic(s.PendingPath(), line)
}

// TryLock acquires a non-blocking PID lockfile in the cache dir so concurrent
// background checks do not stampede. Returns (release, true, nil) on success,
// or (nil, false, nil) if another live process holds the lock.
func (s *Store) TryLock() (func(), bool, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, false, fmt.Errorf("create cache dir: %w", err)
	}
	lockPath := filepath.Join(s.Dir, "check.lock")

	// Try creating the lockfile exclusively; if it exists, check for a stale PID.
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, true, nil
		}
		if !os.IsExist(err) {
			return nil, false, fmt.Errorf("acquire lock: %w", err)
		}
		if !isStaleLock(lockPath) {
			return nil, false, nil
		}
		_ = os.Remove(lockPath)
	}
	return nil, false, nil
}

func isStaleLock(lockPath string) bool {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return true
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return true
	}
	// Signal 0 checks whether the process still exists without harming it.
	err = syscall.Kill(pid, 0)
	return err == syscall.ESRCH
}

func writeAtomic(target string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".sup-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
