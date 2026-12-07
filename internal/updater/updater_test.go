package updater

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sup/internal/manifest"
)

func TestApplyGitPullAndPostUpdate(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "remote.git")
	local := filepath.Join(t.TempDir(), "local")
	other := filepath.Join(t.TempDir(), "other")

	mustRun(t, "", "git", "init", "--bare", bare)
	mustRun(t, "", "git", "clone", bare, local)
	configureGitUser(t, local)
	writeFile(t, filepath.Join(local, "a.txt"), "one\n")
	mustRun(t, local, "git", "add", "a.txt")
	mustRun(t, local, "git", "commit", "-m", "initial")
	mustRun(t, local, "git", "push", "-u", "origin", "HEAD")

	mustRun(t, "", "git", "clone", bare, other)
	configureGitUser(t, other)
	writeFile(t, filepath.Join(other, "a.txt"), "two\n")
	mustRun(t, other, "git", "add", "a.txt")
	mustRun(t, other, "git", "commit", "-m", "second")
	mustRun(t, other, "git", "push")

	marker := filepath.Join(local, ".ran-post-update")
	tool := manifest.Tool{
		Name:       "demo",
		Type:       manifest.TypeGit,
		Dir:        local,
		PostUpdate: "touch " + marker,
	}

	var out bytes.Buffer
	if err := Apply(context.Background(), tool, Streams{Stdout: &out, Stderr: &out}); err != nil {
		t.Fatalf("Apply failed: %v\n%s", err, out.String())
	}

	got, err := os.ReadFile(filepath.Join(local, "a.txt"))
	if err != nil || string(got) != "two\n" {
		t.Fatalf("expected updated content, got %q err=%v", string(got), err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected post_update marker to exist: %v", err)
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
