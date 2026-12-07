# Shell integration for sup (fish).
# Source from ~/.config/fish/config.fish to show a one-line notice when updates
# are cached and trigger a detached background check when the cache is stale.

function _sup_shell_hook
    if not status is-interactive
        return 0
    end
    if not type -q sup
        return 0
    end

    # Read the plain-text pending file directly (no subprocess, zero prompt lag).
    set -l cache_base "$HOME/.cache"
    if set -q XDG_CACHE_HOME; and test -n "$XDG_CACHE_HOME"
        set cache_base "$XDG_CACHE_HOME"
    end
    set -l pending_file "$cache_base/sup/pending"
    if test -s "$pending_file"
        set -l pending (string trim -- (cat "$pending_file"))
        if test -n "$pending"
            printf "sup: updates available (%s) — run 'sup'\n" "$pending"
        end
    end

    # Spawn a detached background check so shell startup returns immediately.
    set -l interval "4h"
    if set -q SUP_CHECK_INTERVAL; and test -n "$SUP_CHECK_INTERVAL"
        set interval "$SUP_CHECK_INTERVAL"
    end
    command sup check --if-stale "$interval" --quiet </dev/null >/dev/null 2>&1 &
    disown 2>/dev/null
end

_sup_shell_hook
