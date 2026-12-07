// Package manifest loads and validates tool definitions from sup's tools.d directory.
package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	TypeGit     = "git"
	TypeCommand = "command"
)

// Tool describes a single registered tool that sup can check and update.
type Tool struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	Dir        string `json:"dir,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Check      string `json:"check,omitempty"`
	Update     string `json:"update,omitempty"`
	PostUpdate string `json:"post_update,omitempty"`
	SourcePath string `json:"-"`
}

// DefaultDir returns the default drop-in directory for tool manifests.
func DefaultDir() (string, error) {
	// Respect XDG_CONFIG_HOME when set; otherwise fall back to ~/.config.
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "sup", "tools.d"), nil
}

// LoadDir reads all *.json manifests in dir, returning them sorted by tool name.
// A missing directory is treated as an empty list.
func LoadDir(dir string) ([]Tool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read manifests dir %s: %w", dir, err)
	}

	// Parse each JSON file in the directory and track duplicate tool names.
	var tools []Tool
	seen := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		tool, err := LoadFile(path)
		if err != nil {
			return nil, err
		}
		if prev, exists := seen[tool.Name]; exists {
			return nil, fmt.Errorf("duplicate tool name %q in %s and %s", tool.Name, prev, path)
		}
		seen[tool.Name] = path
		tools = append(tools, tool)
	}

	sort.Slice(tools, func(i, j int) bool {
		return tools[i].Name < tools[j].Name
	})
	return tools, nil
}

// LoadFile reads, normalizes, and validates a single JSON manifest file.
func LoadFile(path string) (Tool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Tool{}, fmt.Errorf("read %s: %w", path, err)
	}

	var tool Tool
	if err := json.Unmarshal(data, &tool); err != nil {
		return Tool{}, fmt.Errorf("parse %s: %w", path, err)
	}
	tool.SourcePath = path

	if err := normalizeAndValidate(&tool); err != nil {
		return Tool{}, fmt.Errorf("invalid manifest %s: %w", path, err)
	}
	return tool, nil
}

func normalizeAndValidate(tool *Tool) error {
	// Default the name to the filename stem when omitted.
	if strings.TrimSpace(tool.Name) == "" {
		base := filepath.Base(tool.SourcePath)
		tool.Name = strings.TrimSuffix(base, filepath.Ext(base))
	}

	// Infer tool type when omitted: git if Dir is set without custom commands.
	if tool.Type == "" {
		if tool.Check == "" && tool.Update == "" && tool.Dir != "" {
			tool.Type = TypeGit
		} else {
			tool.Type = TypeCommand
		}
	}

	// Expand a leading tilde in Dir so manifests stay portable across machines.
	if tool.Dir != "" {
		expanded, err := expandHome(tool.Dir)
		if err != nil {
			return err
		}
		tool.Dir = expanded
	}

	// Validate required fields for the resolved tool type.
	if tool.Type == TypeGit {
		if tool.Dir == "" {
			return fmt.Errorf("git tool %q requires dir", tool.Name)
		}
	} else if tool.Type == TypeCommand {
		if tool.Check == "" {
			return fmt.Errorf("command tool %q requires check", tool.Name)
		}
		if tool.Update == "" {
			return fmt.Errorf("command tool %q requires update", tool.Name)
		}
	} else {
		return fmt.Errorf("unsupported type %q (expected %q or %q)", tool.Type, TypeGit, TypeCommand)
	}

	return nil
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}
