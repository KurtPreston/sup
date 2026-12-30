// Package checker runs parallel update checks across registered tools.
package checker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"sup/internal/cache"
	"sup/internal/manifest"
)

const (
	defaultTimeout     = 30 * time.Second
	defaultConcurrency = 8
)

// Options configures a parallel check run.
type Options struct {
	Timeout     time.Duration
	Concurrency int
}

// RunAll checks all tools concurrently and returns results in the same order as tools.
func RunAll(ctx context.Context, tools []manifest.Tool, opts Options) []cache.ToolResult {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	limit := opts.Concurrency
	if limit <= 0 {
		limit = defaultConcurrency
	}

	results := make([]cache.ToolResult, len(tools))
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup

	// Fan out checks with bounded concurrency while preserving input ordering.
	for i, tool := range tools {
		wg.Add(1)
		go func(idx int, t manifest.Tool) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			toolCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			results[idx] = CheckOne(toolCtx, t)
		}(i, tool)
	}

	wg.Wait()
	return results
}

// CheckOne runs the update check for a single tool.
func CheckOne(ctx context.Context, tool manifest.Tool) cache.ToolResult {
	if tool.Type == manifest.TypeGit {
		return checkGit(ctx, tool)
	}
	return checkCommand(ctx, tool)
}

func checkGit(ctx context.Context, tool manifest.Tool) cache.ToolResult {
	res := cache.ToolResult{Name: tool.Name}

	if _, err := os.Stat(tool.Dir); err != nil {
		res.Status = cache.StatusError
		res.Detail = fmt.Sprintf("dir not found: %s", tool.Dir)
		return res
	}

	// Verify we are on a named branch matching the configured or remote default branch.
	branch, err := runGit(ctx, tool.Dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		res.Status = cache.StatusError
		res.Detail = firstLine(err.Error())
		return res
	}
	expectedBranch := tool.Branch
	if expectedBranch == "" {
		expectedBranch = defaultRemoteBranch(ctx, tool.Dir)
	}
	if branch == "HEAD" {
		res.Status = cache.StatusSkipped
		res.Detail = "detached HEAD"
		return res
	} else if expectedBranch != "" && branch != expectedBranch {
		res.Status = cache.StatusSkipped
		res.Detail = fmt.Sprintf("on branch %s (expected %s)", branch, expectedBranch)
		return res
	}

	// Skip repos with uncommitted changes so sup never clobbers work in progress.
	dirty, err := runGit(ctx, tool.Dir, "status", "--porcelain")
	if err != nil {
		res.Status = cache.StatusError
		res.Detail = firstLine(err.Error())
		return res
	}
	if dirty != "" {
		res.Status = cache.StatusSkipped
		res.Detail = "dirty working tree"
		return res
	}

	// Ensure an upstream tracking branch exists before fetching.
	if _, err := runGit(ctx, tool.Dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err != nil {
		res.Status = cache.StatusSkipped
		res.Detail = "no upstream branch"
		return res
	}

	// Fetch remote refs and count how many commits HEAD is behind its upstream.
	if _, err := runGit(ctx, tool.Dir, "fetch", "--quiet"); err != nil {
		res.Status = cache.StatusError
		res.Detail = firstLine(err.Error())
		return res
	}
	countStr, err := runGit(ctx, tool.Dir, "rev-list", "--count", "HEAD..@{u}")
	if err != nil {
		res.Status = cache.StatusError
		res.Detail = firstLine(err.Error())
		return res
	}

	behind, err := strconv.Atoi(strings.TrimSpace(countStr))
	if err != nil {
		res.Status = cache.StatusError
		res.Detail = fmt.Sprintf("unexpected rev-list output: %q", countStr)
		return res
	}
	if behind == 0 {
		res.Status = cache.StatusUpToDate
		return res
	}

	res.Status = cache.StatusUpdateAvailable
	if behind == 1 {
		res.Detail = "1 commit behind"
	} else {
		res.Detail = fmt.Sprintf("%d commits behind", behind)
	}
	return res
}

func checkCommand(ctx context.Context, tool manifest.Tool) cache.ToolResult {
	res := cache.ToolResult{Name: tool.Name}

	cmd := exec.CommandContext(ctx, "sh", "-c", tool.Check)
	if tool.Dir != "" {
		cmd.Dir = tool.Dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Interpret the command exit-code contract: 0=update, 1=up-to-date, 2=skipped, else=error.
	err := cmd.Run()
	if err == nil {
		res.Status = cache.StatusUpdateAvailable
		res.Detail = firstLine(stdout.String())
		return res
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		if code == 1 {
			res.Status = cache.StatusUpToDate
			return res
		} else if code == 2 {
			res.Status = cache.StatusSkipped
			res.Detail = firstNonEmpty(stdout.String(), stderr.String())
			return res
		}
	}

	res.Status = cache.StatusError
	res.Detail = firstNonEmpty(stderr.String(), stdout.String(), err.Error())
	return res
}

func defaultRemoteBranch(ctx context.Context, dir string) string {
	ref, err := runGit(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(ref, "origin/")
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := firstNonEmpty(stderr.String(), stdout.String(), err.Error())
		return "", errors.New(msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstNonEmpty(candidates ...string) string {
	for _, c := range candidates {
		if line := firstLine(c); line != "" {
			return line
		}
	}
	return ""
}
