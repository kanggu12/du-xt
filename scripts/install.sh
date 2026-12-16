#!/bin/sh
# Install duxt on Linux from a GitHub release. Each release carries this script
# with the release written in here and below, and installs that release for the
# machine it runs on:
#
#   curl -fsSL https://github.com/kanggu12/du-xt/releases/download/vX.Y.Z/du-xt-X.Y.Z-linux-installer.sh | sh
#
# Settings, all optional:
#   DUXT_VERSION   release to install (default: the release this script came
#                  with; this copy in the repository installs the latest)
#   DUXT_BIN_DIR   where the binary goes (default: ~/.local/bin)
#   DUXT_BASE_URL  where releases are downloaded from (mirrors, tests)
set -eu

# The release this script installs. scripts/installers.sh writes it into the
# copy each release carries; empty here, so a run from the repository installs
# the latest.
release=""

repo=kanggu12/du-xt
base=${DUXT_BASE_URL:-https://github.com/$repo/releases/download}
# From GitHub, HTTPS only, redirects too, and TLS 1.2 or newer: a downgrade
# on the way cannot hand over another binary with its own checksums. A mirror
# named in DUXT_BASE_URL is taken as given.
secure="--proto =https --proto-redir =https --tlsv1.2"
[ -n "${DUXT_BASE_URL:-}" ] && from="" || from=$secure
# Without HOME (a bare container, a service) there is no ~/.local/bin to
# fall back on.
[ -n "${DUXT_BIN_DIR:-}" ] || [ -n "${HOME:-}" ] || { printf 'duxt install: set DUXT_BIN_DIR or HOME\n' >&2; exit 1; }
bin_dir=${DUXT_BIN_DIR:-$HOME/.local/bin}

say() { printf '%s\n' "$*"; }
fail() {
  printf 'duxt install: %s\n' "$*" >&2
  exit 1
}

# Releases are built for Linux. The words are those of the release's file
# names: x64 for what uname -m calls x86_64, arm64 for aarch64.
case "$(uname -s)" in
  Linux) ;;
  *) fail "no release for $(uname -s) yet; with Go: go install github.com/kanggu12/du-xt/cmd/duxt@latest" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=x64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no release for $(uname -m); with Go: go install github.com/kanggu12/du-xt/cmd/duxt@latest" ;;
esac
command -v curl >/dev/null 2>&1 || fail "curl is needed"
command -v tar >/dev/null 2>&1 || fail "tar is needed"

# The release asked for, else the one this script came with, else the latest:
# where github.com/<repo>/releases/latest redirects.
version=${DUXT_VERSION:-$release}
if [ -z "$version" ]; then
  # shellcheck disable=SC2086 # the options are words of their own
  url=$(curl $secure -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
    fail "could not find the latest release; on a network that cannot reach GitHub, set DUXT_BASE_URL and DUXT_VERSION"
  # A release redirects to its tag. With none published yet, GitHub lands on
  # the list of releases instead, whose last word is not a version.
  case "$url" in
    */releases/tag/?*) version=${url##*/} ;;
    *) fail "no release published yet; set DUXT_VERSION or build from source" ;;
  esac
fi
case "$version" in
  v*) ;;
  *) version=v$version ;;
esac

# Every file of a release starts with the name and the version, without its v,
# and the archive holds a folder of the same name: du-xt-0.1.0-linux-x64.
name="du-xt-${version#v}-linux-$arch"
archive="$name.tar.gz"
sums="du-xt-${version#v}-checksums.txt"
tmp=$(mktemp -d)
# The new binary is written under this name first, beside the one it replaces.
new="$bin_dir/.duxt.$$"
# The download goes away however the script ends, and a binary that is not whole.
# A signal also stops the install there, with the status a shell gives for it.
trap 'rm -rf "$tmp"; rm -f "$new"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

say "downloading $archive"
# shellcheck disable=SC2086 # the options are words of their own
curl $from -fsSL "$base/$version/$archive" -o "$tmp/$archive" || fail "could not download $archive"
# shellcheck disable=SC2086
curl $from -fsSL "$base/$version/$sums" -o "$tmp/$sums" || fail "could not download $sums"

# Refuse a download whose checksum does not match the release's list.
want=$(grep " $archive\$" "$tmp/$sums" | cut -d' ' -f1)
[ -n "$want" ] || fail "$archive is not in $sums"
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$archive" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/$archive" | cut -d' ' -f1)
fi
[ "$got" = "$want" ] || fail "checksum mismatch for $archive"

# Only the binary, out of the archive's folder.
tar -xzf "$tmp/$archive" -C "$tmp" "$name/duxt"
mkdir -p "$bin_dir"
# mv would put it into a folder of that name, and say nothing.
[ ! -d "$bin_dir/duxt" ] || fail "$bin_dir/duxt is a folder; set DUXT_BIN_DIR to install somewhere else"
# On a full disk this fails, and the duxt that is there stays.
install -m 0755 "$tmp/$name/duxt" "$new" || fail "could not write to $bin_dir"
mv -f "$new" "$bin_dir/duxt" || fail "could not write $bin_dir/duxt"
say "installed $bin_dir/duxt"

# Tell people when the binary is not on their PATH yet.
case ":$PATH:" in
  *":$bin_dir:"*) ;;
  *) say "add $bin_dir to your PATH to run duxt by name" ;;
esac
