# Shell integration for sup (bash and zsh).
# Source from ~/.bashrc or ~/.zshrc to show a one-line notice when updates are
# cached and trigger a detached background check when the cache is stale.

_sup_shell_hook() {
  # Only run in interactive shells when sup is installed.
  case "$-" in
    *i*) ;;
    *) return 0 ;;
  esac
  command -v sup >/dev/null 2>&1 || return 0

  # Read the plain-text pending file directly (no subprocess, zero prompt lag).
  local cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/sup"
  local pending_file="$cache_dir/pending"
  if [ -s "$pending_file" ]; then
    local pending
    IFS= read -r pending < "$pending_file"
    if [ -n "$pending" ]; then
      printf 'sup: updates available (%s) — run '\''sup'\''\n' "$pending"
    fi
  fi

  # Spawn a detached background check in a subshell so bash/zsh prints no job notice.
  local interval="${SUP_CHECK_INTERVAL:-4h}"
  ( sup check --if-stale "$interval" --quiet </dev/null >/dev/null 2>&1 & )
}

_sup_shell_hook
