package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDirMissingReturnsEmpty(t *testing.T) {
	tools, err := LoadDir(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Fatalf("expected nil error for missing dir, got %v", err)
	}
	if len(tools) != 0 {
		t.Fatalf("expected 0 tools, got %d", len(tools))
	}
}

func TestLoadDirSortsAndExpandsHome(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "z-tool.json"), `{"name":"zebra","type":"git","dir":"~/Code/zebra"}`)
	writeFile(t, filepath.Join(dir, "a-tool.json"), `{"name":"alpha","check":"alpha --check","update":"alpha update"}`)
	writeFile(t, filepath.Join(dir, "README.txt"), "ignored")

	tools, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
	if tools[0].Name != "alpha" || tools[0].Type != TypeCommand {
		t.Fatalf("unexpected first tool: %+v", tools[0])
	}
	if tools[1].Name != "zebra" || tools[1].Type != TypeGit {
		t.Fatalf("unexpected second tool: %+v", tools[1])
	}
	if strings.HasPrefix(tools[1].Dir, "~") {
		t.Fatalf("expected tilde to be expanded, got %q", tools[1].Dir)
	}
}

func TestLoadDirRejectsDuplicateNames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "one.json"), `{"name":"dup","type":"git","dir":"/tmp/a"}`)
	writeFile(t, filepath.Join(dir, "two.json"), `{"name":"dup","type":"git","dir":"/tmp/b"}`)

	if _, err := LoadDir(dir); err == nil {
		t.Fatalf("expected duplicate name error")
	}
}

func TestLoadFileValidationErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		body string
	}{
		{"git-missing-dir", `{"name":"x","type":"git"}`},
		{"cmd-missing-check", `{"name":"x","type":"command","update":"run"}`},
		{"cmd-missing-update", `{"name":"x","type":"command","check":"run"}`},
		{"bad-type", `{"name":"x","type":"other"}`},
	}

	for _, tc := range cases {
		path := filepath.Join(dir, tc.name+".json")
		writeFile(t, path, tc.body)
		if _, err := LoadFile(path); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func writeFile(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
