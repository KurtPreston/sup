#!/usr/bin/env bash
# Download a prebuilt sup release, install the binary and shell hooks, and
# register sup with itself. Safe to pipe from curl:
#
#   curl -fsSL https://raw.githubusercontent.com/KurtPreston/sup/main/install.sh | bash
#
# Environment overrides:
#   SUP_VERSION  release tag to install (e.g. v0.1.0); defaults to the latest release
#   SUP_REPO     owner/repo to install from (default: KurtPreston/sup)
#   PREFIX       install prefix for the binary (default: $HOME/.local -> $PREFIX/bin)
set -euo pipefail

repo="${SUP_REPO:-KurtPreston/sup}"
prefix="${PREFIX:-$HOME/.local}"
bindir="$prefix/bin"
sharedir="${XDG_DATA_HOME:-$HOME/.local/share}/sup"
configdir="${XDG_CONFIG_HOME:-$HOME/.config}/sup/tools.d"

die() { echo "error: $*" >&2; exit 1; }

# Prefer curl, fall back to wget.
if command -v curl >/dev/null 2>&1; then
  fetch_to() { curl -fsSL "$1" -o "$2"; }
  resolve() { curl -fsSLI -o /dev/null -w '%{url_effective}' "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch_to() { wget -qO "$2" "$1"; }
  resolve() {
    wget -q --max-redirect=0 -S -O /dev/null "$1" 2>&1 |
      awk 'tolower($1) == "location:" { print $2; exit }'
  }
else
  die "need curl or wget to download sup"
fi

# Map uname to the GOOS/GOARCH names GoReleaser uses in archive filenames.
os="$(uname -s)"
case "$os" in
  Linux)  os="linux" ;;
  Darwin) os="darwin" ;;
  *) die "unsupported OS: $os (sup ships linux and darwin builds)" ;;
esac

arch="$(uname -m)"
case "$arch" in
  x86_64 | amd64) arch="amd64" ;;
  arm64 | aarch64) arch="arm64" ;;
  *) die "unsupported architecture: $arch (sup ships amd64 and arm64 builds)" ;;
esac

# Resolve the latest release tag via redirect to avoid GitHub API rate limits.
tag="${SUP_VERSION:-}"
if [ -z "$tag" ]; then
  url="$(resolve "https://github.com/$repo/releases/latest" || true)"
  tag="$(printf '%s\n' "$url" | sed -n 's#.*/releases/tag/\([^/?]*\).*#\1#p')"
  [ -n "$tag" ] || die "could not determine the latest release of $repo (set SUP_VERSION to pin one)"
fi

archive="sup_${os}_${arch}.tar.gz"
base="https://github.com/$repo/releases/download/$tag"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading sup $tag ($os/$arch)..."
fetch_to "$base/$archive" "$tmp/$archive" || die "could not download $base/$archive"

# Verify SHA-256 checksum when checksums.txt and a sha256 tool are available.
if fetch_to "$base/checksums.txt" "$tmp/checksums.txt" 2>/dev/null; then
  if command -v sha256sum >/dev/null 2>&1; then
    sha256() { sha256sum "$1" | awk '{print $1}'; }
  elif command -v shasum >/dev/null 2>&1; then
    sha256() { shasum -a 256 "$1" | awk '{print $1}'; }
  else
    sha256() { echo ""; }
  fi
  expected="$(grep " ${archive}\$" "$tmp/checksums.txt" | awk '{print $1}')"
  actual="$(sha256 "$tmp/$archive")"
  if [ -n "$expected" ] && [ -n "$actual" ] && [ "$expected" != "$actual" ]; then
    die "checksum mismatch for $archive (expected $expected, got $actual)"
  fi
else
  echo "WARNING: no checksums.txt for $tag; skipping verification." >&2
fi

tar -xzf "$tmp/$archive" -C "$tmp"
[ -f "$tmp/sup" ] || die "archive $archive did not contain a sup binary"

mkdir -p "$bindir" "$sharedir" "$configdir"
install -m 0755 "$tmp/sup" "$bindir/sup"
echo "Installed sup -> $bindir/sup"

for f in sup.sh sup.fish; do
  [ -f "$tmp/shell/$f" ] && install -m 0644 "$tmp/shell/$f" "$sharedir/$f"
done

# Register sup as a client of itself.
cat <<'EOF' > "$configdir/sup.json"
{
  "name": "sup",
  "check": "sup self-update --check",
  "update": "sup self-update"
}
EOF

case ":$PATH:" in
  *":$bindir:"*) ;;
  *) echo "WARNING: $bindir is not on your PATH; add it so 'sup' is found." ;;
esac

cat <<EOF

sup is installed. Run 'sup help' to get started.

To show a one-line notice on shell startup when updates are available:

  bash/zsh:  echo 'source "$sharedir/sup.sh"' >> ~/.bashrc    # or ~/.zshrc
  fish:      echo 'source "$sharedir/sup.fish"' >> ~/.config/fish/config.fish
EOF
