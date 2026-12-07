// Package updater applies updates for registered tools.
package updater

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"sup/internal/manifest"
)

// Streams directs update command output to the caller's writers.
type Streams struct {
	Stdout io.Writer
	Stderr io.Writer
}

// Apply updates a single tool, streaming command output to streams.
func Apply(ctx context.Context, tool manifest.Tool, streams Streams) error {
	if tool.Type == manifest.TypeGit {
		return applyGit(ctx, tool, streams)
	}
	return runShell(ctx, tool.Update, tool.Dir, streams)
}

func applyGit(ctx context.Context, tool manifest.Tool, streams Streams) error {
	// Re-check for a clean working tree right before pulling.
	statusCmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	statusCmd.Dir = tool.Dir
	var buf bytes.Buffer
	statusCmd.Stdout = &buf
	if err := statusCmd.Run(); err != nil {
		return fmt.Errorf("git status in %s: %w", tool.Dir, err)
	}
	if strings.TrimSpace(buf.String()) != "" {
		return fmt.Errorf("refusing to update %s: dirty working tree", tool.Name)
	}

	// Fast-forward pull from upstream so local history is never rewritten.
	pullCmd := exec.CommandContext(ctx, "git", "pull", "--ff-only")
	pullCmd.Dir = tool.Dir
	pullCmd.Stdout = streams.Stdout
	pullCmd.Stderr = streams.Stderr
	if err := pullCmd.Run(); err != nil {
		return fmt.Errorf("git pull in %s: %w", tool.Dir, err)
	}

	if tool.PostUpdate != "" {
		if err := runShell(ctx, tool.PostUpdate, tool.Dir, streams); err != nil {
			return fmt.Errorf("post_update for %s: %w", tool.Name, err)
		}
	}
	return nil
}

func runShell(ctx context.Context, script string, dir string, streams Streams) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout = streams.Stdout
	cmd.Stderr = streams.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("command failed: %w", err)
	}
	return nil
}
