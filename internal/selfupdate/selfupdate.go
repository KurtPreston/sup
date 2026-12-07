// Package selfupdate implements `sup self-update`: it checks for or installs
// the latest GitHub release of sup in place.
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultRepo = "KurtPreston/sup"
	binaryName  = "sup"
)

var shellFiles = []string{"sup.sh", "sup.fish"}
var defaultDownloadBase = "https://github.com"

// Options configures a self-update check or install run.
type Options struct {
	Repo           string
	CurrentVersion string
	TargetVersion  string
	Force          bool
}

// Result reports the outcome of a check or update run.
type Result struct {
	UpToDate     bool
	FromVersion  string
	ToVersion    string
	BinaryPath   string
	ShellUpdated []string
}

// Check resolves the latest release tag and reports whether an update is available
// without downloading or modifying any files.
func Check(opts Options) (Result, error) {
	c, opts := newClient(opts)
	return c.check(opts)
}

// Run resolves the target release and installs it atomically over the running binary.
func Run(opts Options) (Result, error) {
	c, opts := newClient(opts)
	return c.run(opts)
}

func newClient(opts Options) (*client, Options) {
	if opts.Repo == "" {
		opts.Repo = envOr("SUP_REPO", DefaultRepo)
	}
	if opts.TargetVersion == "" {
		opts.TargetVersion = os.Getenv("SUP_VERSION")
	}
	c := &client{
		repo:   opts.Repo,
		dlBase: defaultDownloadBase,
		http:   &http.Client{Timeout: 5 * time.Minute},
	}
	return c, opts
}

type client struct {
	repo       string
	dlBase     string
	http       *http.Client
	binaryPath string
}

func (c *client) check(opts Options) (Result, error) {
	res := Result{FromVersion: opts.CurrentVersion}
	tag := opts.TargetVersion
	if tag == "" {
		latest, err := c.latestTag()
		if err != nil {
			return res, err
		}
		tag = latest
	}
	res.ToVersion = tag
	res.UpToDate = !opts.Force && sameVersion(opts.CurrentVersion, tag)
	return res, nil
}

func (c *client) run(opts Options) (Result, error) {
	res, err := c.check(opts)
	if err != nil || res.UpToDate {
		return res, err
	}

	if !supportedPlatform() {
		return res, fmt.Errorf("no prebuilt sup for %s (releases ship linux/darwin on amd64/arm64)", platform())
	}

	exe, err := c.targetBinary()
	if err != nil {
		return res, err
	}
	res.BinaryPath = exe

	// Download the release archive and verify its SHA-256 checksum.
	archive := assetName()
	data, err := c.fetchArchive(res.ToVersion, archive)
	if err != nil {
		return res, err
	}
	if err := c.verify(res.ToVersion, archive, data); err != nil {
		return res, err
	}

	// Extract the binary and atomically swap it into place.
	bin, shells, err := extractArchive(data)
	if err != nil {
		return res, err
	}
	if err := replaceFile(exe, bin, 0o755); err != nil {
		return res, err
	}
	res.ShellUpdated = refreshShellScripts(shells)
	return res, nil
}

func (c *client) latestTag() (string, error) {
	// Resolve /releases/latest via HTTP redirect to avoid GitHub API rate limits.
	loc, err := c.redirect(c.dlBase + "/" + c.repo + "/releases/latest")
	if err != nil {
		return "", fmt.Errorf("resolve latest release of %s: %w", c.repo, err)
	}
	tag := tagFromReleaseURL(loc)
	if tag == "" {
		return "", fmt.Errorf("no tagged release found for %s", c.repo)
	}
	return tag, nil
}

func (c *client) redirect(url string) (string, error) {
	noFollow := &http.Client{
		Timeout: c.http.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := noFollow.Get(url)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("unexpected status %d from %s", resp.StatusCode, url)
	}
	return resp.Header.Get("Location"), nil
}

func (c *client) fetchArchive(tag string, archive string) ([]byte, error) {
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", c.dlBase, c.repo, tag, archive)
	return c.getBytes(url)
}

func (c *client) verify(tag string, archive string, data []byte) error {
	url := fmt.Sprintf("%s/%s/releases/download/%s/checksums.txt", c.dlBase, c.repo, tag)
	body, err := c.getBytes(url)
	if err != nil {
		return fmt.Errorf("fetch checksums.txt: %w", err)
	}
	expected := lookupChecksum(string(body), archive)
	if expected == "" {
		return fmt.Errorf("checksum for %s not found in checksums.txt", archive)
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if !strings.EqualFold(expected, actual) {
		return fmt.Errorf("checksum mismatch for %s (expected %s, got %s)", archive, expected, actual)
	}
	return nil
}

func (c *client) getBytes(url string) ([]byte, error) {
	resp, err := c.http.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s returned %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c *client) targetBinary() (string, error) {
	if c.binaryPath != "" {
		return c.binaryPath, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return exe, nil
	}
	return resolved, nil
}

func extractArchive(data []byte) ([]byte, map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("open gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var bin []byte
	shells := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read tar: %w", err)
		}
		base := filepath.Base(hdr.Name)
		if base == binaryName && hdr.Typeflag == tar.TypeReg {
			bin, err = io.ReadAll(tr)
			if err != nil {
				return nil, nil, err
			}
		} else if isShellFile(base) && hdr.Typeflag == tar.TypeReg {
			content, err := io.ReadAll(tr)
			if err != nil {
				return nil, nil, err
			}
			shells[base] = content
		}
	}

	if len(bin) == 0 {
		return nil, nil, fmt.Errorf("archive did not contain %s binary", binaryName)
	}
	return bin, shells, nil
}

func refreshShellScripts(shells map[string][]byte) []string {
	if len(shells) == 0 {
		return nil
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		base = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(base, "sup")
	if _, err := os.Stat(dir); err != nil {
		return nil
	}

	var updated []string
	for name, content := range shells {
		target := filepath.Join(dir, name)
		if err := replaceFile(target, content, 0o644); err == nil {
			updated = append(updated, target)
		}
	}
	return updated
}

func replaceFile(target string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".sup-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func tagFromReleaseURL(loc string) string {
	idx := strings.Index(loc, "/releases/tag/")
	if idx < 0 {
		return ""
	}
	rest := loc[idx+len("/releases/tag/"):]
	if q := strings.IndexAny(rest, "?#/"); q >= 0 {
		rest = rest[:q]
	}
	return strings.TrimSpace(rest)
}

func lookupChecksum(body string, archive string) string {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == archive {
			return fields[0]
		}
	}
	return ""
}

func sameVersion(current string, target string) bool {
	c := strings.TrimPrefix(strings.TrimSpace(current), "v")
	t := strings.TrimPrefix(strings.TrimSpace(target), "v")
	return c != "" && c == t
}

func supportedPlatform() bool {
	osOK := runtime.GOOS == "linux" || runtime.GOOS == "darwin"
	archOK := runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
	return osOK && archOK
}

func platform() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

func assetName() string {
	return fmt.Sprintf("sup_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
}

func isShellFile(name string) bool {
	for _, s := range shellFiles {
		if s == name {
			return true
		}
	}
	return false
}

func envOr(key string, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
