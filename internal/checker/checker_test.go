package checker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sup/internal/cache"
	"sup/internal/manifest"
)

func TestCheckCommandExitCodes(t *testing.T) {
	cases := []struct {
		name       string
		script     string
		wantStatus string
		wantDetail string
	}{
		{"update-available", "echo 'v1.0 -> v1.1'; exit 0", cache.StatusUpdateAvailable, "v1.0 -> v1.1"},
		{"up-to-date", "exit 1", cache.StatusUpToDate, ""},
		{"skipped", "echo 'dirty tree'; exit 2", cache.StatusSkipped, "dirty tree"},
		{"error", "echo 'boom' >&2; exit 3", cache.StatusError, "boom"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := manifest.Tool{Name: tc.name, Type: manifest.TypeCommand, Check: tc.script, Update: "true"}
			got := CheckOne(context.Background(), tool)
			if got.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q (detail=%q)", got.Status, tc.wantStatus, got.Detail)
			}
			if got.Detail != tc.wantDetail {
				t.Fatalf("detail = %q, want %q", got.Detail, tc.wantDetail)
			}
		})
	}
}

func TestCheckGitDetectsBehindAndDirty(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "remote.git")
	local := filepath.Join(t.TempDir(), "local")
	other := filepath.Join(t.TempDir(), "other")

	// Set up a bare remote, initial clone, and a second clone to push an upstream commit.
	mustRun(t, "", "git", "init", "--bare", bare)
	mustRun(t, "", "git", "clone", bare, local)
	configureGitUser(t, local)
	writeFile(t, filepath.Join(local, "a.txt"), "one\n")
	mustRun(t, local, "git", "add", "a.txt")
	mustRun(t, local, "git", "commit", "-m", "initial")
	mustRun(t, local, "git", "push", "-u", "origin", "HEAD")

	tool := manifest.Tool{Name: "demo", Type: manifest.TypeGit, Dir: local}

	// Initially up to date.
	res := CheckOne(context.Background(), tool)
	if res.Status != cache.StatusUpToDate {
		t.Fatalf("expected up_to_date, got %+v", res)
	}

	// Push a commit from another clone so local is 1 commit behind.
	mustRun(t, "", "git", "clone", bare, other)
	configureGitUser(t, other)
	writeFile(t, filepath.Join(other, "a.txt"), "two\n")
	mustRun(t, other, "git", "add", "a.txt")
	mustRun(t, other, "git", "commit", "-m", "second")
	mustRun(t, other, "git", "push")

	res = CheckOne(context.Background(), tool)
	if res.Status != cache.StatusUpdateAvailable || res.Detail != "1 commit behind" {
		t.Fatalf("expected 1 commit behind, got %+v", res)
	}

	// Dirty the local repo and verify checker skips it safely.
	writeFile(t, filepath.Join(local, "wip.txt"), "uncommitted\n")
	res = CheckOne(context.Background(), tool)
	if res.Status != cache.StatusSkipped || res.Detail != "dirty working tree" {
		t.Fatalf("expected dirty working tree skip, got %+v", res)
	}
}

func TestCheckGitDetectsNonDefaultBranch(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "remote.git")
	local := filepath.Join(t.TempDir(), "local")

	// Set up a bare remote with a default branch and clone it so origin/HEAD is recorded.
	mustRun(t, "", "git", "init", "--bare", "-b", "trunk", bare)
	seed := filepath.Join(t.TempDir(), "seed")
	mustRun(t, "", "git", "clone", bare, seed)
	configureGitUser(t, seed)
	writeFile(t, filepath.Join(seed, "a.txt"), "one\n")
	mustRun(t, seed, "git", "add", "a.txt")
	mustRun(t, seed, "git", "commit", "-m", "initial")
	mustRun(t, seed, "git", "push", "-u", "origin", "trunk")

	mustRun(t, "", "git", "clone", bare, local)
	configureGitUser(t, local)
	mustRun(t, local, "git", "switch", "-c", "feature")
	mustRun(t, local, "git", "push", "-u", "origin", "feature")

	// Without an explicit branch in the manifest, sup detects origin/HEAD ("trunk").
	tool := manifest.Tool{Name: "demo", Type: manifest.TypeGit, Dir: local}
	res := CheckOne(context.Background(), tool)
	if res.Status != cache.StatusSkipped || res.Detail != "on branch feature (expected trunk)" {
		t.Fatalf("expected non-default branch skip, got %+v", res)
	}

	// An explicit branch in the manifest overrides origin/HEAD.
	tool.Branch = "feature"
	res = CheckOne(context.Background(), tool)
	if res.Status != cache.StatusUpToDate {
		t.Fatalf("expected up_to_date when explicit branch matches, got %+v", res)
	}
}

func configureGitUser(t *testing.T, dir string) {
	t.Helper()
	mustRun(t, dir, "git", "config", "user.name", "Test")
	mustRun(t, dir, "git", "config", "user.email", "test@example.com")
}

func mustRun(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
	}
}

func writeFile(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
