# sup

A lightweight personal updater (`single update`) for keeping your own tools and repos current across machines without slowing down your shell.

Each tool drops a small JSON manifest into `~/.config/sup/tools.d/`. A shell hook checks a local cache file on login (no network calls in your prompt) and prints a one-line notice when updates are ready. Running `sup` lets you pick which updates to apply.

## Install

Prebuilt binary (Linux/macOS, amd64/arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/KurtPreston/sup/main/install.sh | bash
```

Or from source:

```sh
make install
```

### Shell integration

Source the hook in your shell config for zero-latency login notices and lazy background checks (default cooldown: 4 hours, override with `SUP_CHECK_INTERVAL`):

```sh
# bash / zsh
source "${XDG_DATA_HOME:-$HOME/.local/share}/sup/sup.sh"

# fish
source (set -q XDG_DATA_HOME; and echo $XDG_DATA_HOME; or echo ~/.local/share)/sup/sup.fish
```

## Usage

```sh
sup                 # check in parallel and interactively select updates to apply
sup --yes           # apply all available updates without prompting
sup --cached        # use cached check results instead of re-checking
sup check           # check all registered tools and refresh the cache
sup list            # list registered tools and last cached status
sup self-update     # update sup itself to the latest GitHub release
```

## Registering tools

Drop a `*.json` file into `${XDG_CONFIG_HOME:-~/.config}/sup/tools.d/`.

### Git repository

Built-in git support checks for a clean working tree, fetches upstream, counts commits behind, pulls with `--ff-only`, and runs an optional `post_update` command:

```json
{
  "name": "dotfiles",
  "type": "git",
  "dir": "~/Code/dotfiles",
  "post_update": "./install.sh --yes"
}
```

### Custom command

For self-updating binaries or tools with custom check logic:

```json
{
  "name": "mytool",
  "check": "mytool update --check",
  "update": "mytool update"
}
```

`check` exit code contract:
- `0` — update available (optional first line of stdout shown as detail)
- `1` — up to date
- `2` — skipped (optional first line of stdout/stderr shown as reason)
- anything else — error
