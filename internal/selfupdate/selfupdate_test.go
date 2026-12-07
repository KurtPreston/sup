package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckAndRunSelfUpdate(t *testing.T) {
	payload := []byte("#!/bin/sh\necho new-sup\n")
	archive := buildTarGz(t, "sup", payload)
	sum := sha256.Sum256(archive)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName())

	// Spin up a mock GitHub server serving /releases/latest and release assets.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/owner/sup/releases/latest":
			http.Redirect(w, r, "/owner/sup/releases/tag/v0.2.0", http.StatusFound)
		case "/owner/sup/releases/download/v0.2.0/" + assetName():
			_, _ = w.Write(archive)
		case "/owner/sup/releases/download/v0.2.0/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "sup")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatalf("write target: %v", err)
	}

	c := &client{repo: "owner/sup", dlBase: srv.URL, http: srv.Client(), binaryPath: target}

	// Check should detect v0.1.0 -> v0.2.0.
	chk, err := c.check(Options{CurrentVersion: "0.1.0"})
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if chk.UpToDate || chk.ToVersion != "v0.2.0" {
		t.Fatalf("unexpected check result: %+v", chk)
	}

	// Run should atomically replace the target binary.
	res, err := c.run(Options{CurrentVersion: "0.1.0"})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if res.UpToDate || res.ToVersion != "v0.2.0" {
		t.Fatalf("unexpected run result: %+v", res)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("binary not replaced: got=%q err=%v", string(got), err)
	}

	// Already on v0.2.0 should report UpToDate.
	chk2, err := c.check(Options{CurrentVersion: "v0.2.0"})
	if err != nil || !chk2.UpToDate {
		t.Fatalf("expected up-to-date, got %+v err=%v", chk2, err)
	}
}

func buildTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("write body: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}
