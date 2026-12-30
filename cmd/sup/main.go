// Command sup checks and updates personal tools registered in tools.d.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"sup/internal/cache"
	"sup/internal/checker"
	"sup/internal/manifest"
	"sup/internal/selfupdate"
	"sup/internal/ui"
	"sup/internal/updater"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s %s\n", ui.Red(os.Stderr, "error:"), err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return cmdUpdate(args)
	}
	switch args[0] {
	case "check":
		return cmdCheck(args[1:])
	case "list":
		return cmdList(args[1:])
	case "self-update":
		return cmdSelfUpdate(args[1:])
	case "version", "-v", "--version":
		fmt.Printf("sup %s (commit %s, built %s)\n", version, commit, date)
		return nil
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (run 'sup help' for usage)", args[0])
	}
}

func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("sup", flag.ContinueOnError)
	yes := fs.Bool("yes", false, "apply all available updates without prompting")
	fs.BoolVar(yes, "y", false, "apply all available updates without prompting")
	useCached := fs.Bool("cached", false, "use cached check results instead of re-checking")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tools, store, err := loadEnv()
	if err != nil {
		return err
	}
	if len(tools) == 0 {
		dir, _ := manifest.DefaultDir()
		fmt.Printf("No tools registered in %s\n", dir)
		return nil
	}

	// Obtain check results either from cache or by running a fresh parallel check.
	results, err := resolveResults(tools, store, *useCached)
	if err != nil {
		return err
	}

	byName := make(map[string]manifest.Tool, len(tools))
	for _, t := range tools {
		byName[t.Name] = t
	}

	// Partition results into actionable updates vs. skipped/errored notes.
	var pending []cache.ToolResult
	var notes []cache.ToolResult
	for _, r := range results {
		if r.Status == cache.StatusUpdateAvailable {
			pending = append(pending, r)
		} else if r.Status == cache.StatusSkipped || r.Status == cache.StatusError {
			notes = append(notes, r)
		}
	}

	if len(pending) == 0 {
		fmt.Println(ui.Green(os.Stdout, "All tools up to date."))
		printNotes(notes)
		return nil
	}

	// Surface skipped and errored tools up front so they aren't hidden behind the prompt.
	printNotes(notes)

	// Let the user select which pending tools to update (all selected by default).
	selected, err := chooseUpdates(pending, *yes)
	if err != nil {
		return err
	}
	if len(selected) == 0 {
		fmt.Println("No updates selected.")
		return nil
	}

	// Apply each selected update sequentially with streamed output.
	ctx := context.Background()
	streams := updater.Streams{Stdout: os.Stdout, Stderr: os.Stderr}
	updatedNames := make(map[string]bool)
	var failed []string
	for _, r := range selected {
		tool, ok := byName[r.Name]
		if !ok {
			continue
		}
		fmt.Printf("\n%s %s\n", ui.Cyan(os.Stdout, "==>"), ui.Bold(os.Stdout, "Updating "+tool.Name))
		if err := updater.Apply(ctx, tool, streams); err != nil {
			fmt.Fprintf(os.Stderr, "%s %s: %v\n", ui.Red(os.Stderr, "failed:"), tool.Name, err)
			failed = append(failed, tool.Name)
		} else {
			updatedNames[tool.Name] = true
		}
	}

	// Mark succeeded tools as up-to-date in the cache so the shell notice clears immediately.
	for i := range results {
		if updatedNames[results[i].Name] {
			results[i].Status = cache.StatusUpToDate
			results[i].Detail = ""
		}
	}
	_ = store.Save(cache.Snapshot{CheckedAt: time.Now().UTC(), Results: results})

	if len(failed) > 0 {
		return fmt.Errorf("updates failed for: %s", strings.Join(failed, ", "))
	}
	return nil
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	quiet := fs.Bool("quiet", false, "suppress output (for background checks)")
	fs.BoolVar(quiet, "q", false, "suppress output")
	ifStale := fs.Duration("if-stale", 0, "skip check if cache is newer than duration (e.g. 4h)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tools, store, err := loadEnv()
	if err != nil {
		return err
	}

	// When running lazily from a shell hook, exit fast if fresh or already locked.
	if *ifStale > 0 {
		if store.IsFresh(*ifStale) {
			return nil
		}
		release, locked, err := store.TryLock()
		if err != nil || !locked {
			return err
		}
		defer release()
		if store.IsFresh(*ifStale) {
			return nil
		}
	}

	results := checker.RunAll(context.Background(), tools, checker.Options{})
	if err := store.Save(cache.Snapshot{CheckedAt: time.Now().UTC(), Results: results}); err != nil {
		return err
	}
	if !*quiet {
		printStatusTable(results)
	}
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	tools, store, err := loadEnv()
	if err != nil {
		return err
	}
	if len(tools) == 0 {
		dir, _ := manifest.DefaultDir()
		fmt.Printf("No tools registered in %s\n", dir)
		return nil
	}

	snap, hasSnap, _ := store.Load()
	statusByName := make(map[string]cache.ToolResult)
	if hasSnap {
		for _, r := range snap.Results {
			statusByName[r.Name] = r
		}
	}

	for _, t := range tools {
		status := ui.Dim(os.Stdout, "unchecked")
		if r, ok := statusByName[t.Name]; ok {
			status = formatStatus(r)
		}
		fmt.Printf("%-16s %-8s %s\n", ui.Bold(os.Stdout, t.Name), ui.Dim(os.Stdout, t.Type), status)
	}
	return nil
}

func cmdSelfUpdate(args []string) error {
	fs := flag.NewFlagSet("self-update", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "check for a newer release without installing (exit 0 if available, 1 if current)")
	force := fs.Bool("force", false, "reinstall even if already on the latest version")
	if err := fs.Parse(args); err != nil {
		return err
	}

	opts := selfupdate.Options{CurrentVersion: version, Force: *force}
	if *checkOnly {
		if version == "dev" && !*force {
			fmt.Println("dev build")
			os.Exit(2)
		}
		res, err := selfupdate.Check(opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(3)
		}
		if res.UpToDate {
			os.Exit(1)
		}
		fmt.Printf("%s -> %s\n", res.FromVersion, res.ToVersion)
		return nil
	}

	res, err := selfupdate.Run(opts)
	if err != nil {
		return err
	}
	if res.UpToDate {
		fmt.Printf("sup %s is already up to date.\n", res.ToVersion)
		return nil
	}
	fmt.Printf("Updated sup %s -> %s (%s)\n", res.FromVersion, res.ToVersion, res.BinaryPath)
	return nil
}

func loadEnv() ([]manifest.Tool, *cache.Store, error) {
	dir, err := manifest.DefaultDir()
	if err != nil {
		return nil, nil, err
	}
	tools, err := manifest.LoadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	store, err := cache.Default()
	if err != nil {
		return nil, nil, err
	}
	return tools, store, nil
}

func resolveResults(tools []manifest.Tool, store *cache.Store, useCached bool) ([]cache.ToolResult, error) {
	if useCached {
		if snap, ok, err := store.Load(); err == nil && ok {
			return snap.Results, nil
		}
	}
	fmt.Println(ui.Dim(os.Stdout, "Checking for updates..."))
	results := checker.RunAll(context.Background(), tools, checker.Options{})
	_ = store.Save(cache.Snapshot{CheckedAt: time.Now().UTC(), Results: results})
	return results, nil
}

func chooseUpdates(pending []cache.ToolResult, yes bool) ([]cache.ToolResult, error) {
	if yes || !ui.IsTTY(os.Stdin) || !ui.IsTTY(os.Stdout) {
		return pending, nil
	}
	items := make([]ui.Item, len(pending))
	for i, r := range pending {
		items[i] = ui.Item{Label: r.Name, Detail: r.Detail, Selected: true}
	}
	indices, confirmed, err := ui.Select(items)
	if err != nil || !confirmed {
		return nil, err
	}
	chosen := make([]cache.ToolResult, 0, len(indices))
	for _, idx := range indices {
		chosen = append(chosen, pending[idx])
	}
	return chosen, nil
}

func printStatusTable(results []cache.ToolResult) {
	if len(results) == 0 {
		fmt.Println("No tools registered.")
		return
	}
	for _, r := range results {
		fmt.Printf("%-16s %s\n", ui.Bold(os.Stdout, r.Name), formatStatus(r))
	}
}

func printNotes(notes []cache.ToolResult) {
	for _, r := range notes {
		fmt.Printf("  %-14s %s\n", r.Name, formatStatus(r))
	}
}

func formatStatus(r cache.ToolResult) string {
	detail := ""
	if r.Detail != "" {
		detail = " (" + r.Detail + ")"
	}
	if r.Status == cache.StatusUpdateAvailable {
		return ui.Cyan(os.Stdout, "update available") + ui.Dim(os.Stdout, detail)
	} else if r.Status == cache.StatusUpToDate {
		return ui.Green(os.Stdout, "up to date")
	} else if r.Status == cache.StatusSkipped {
		return ui.Yellow(os.Stdout, "skipped") + ui.Dim(os.Stdout, detail)
	}
	return ui.Red(os.Stdout, "error") + ui.Dim(os.Stdout, detail)
}

func printUsage() {
	fmt.Print(`sup - single updater for personal tools

Usage:
  sup [--yes|-y] [--cached]          Check and interactively update registered tools
  sup check [--quiet] [--if-stale D] Check all tools and refresh the cache
  sup list                           List registered tools and last cached status
  sup self-update [--check|--force]  Check for or install the latest sup release
  sup version                        Print version information

Manifests live in ${XDG_CONFIG_HOME:-~/.config}/sup/tools.d/*.json
`)
}
