#!/bin/sh
# Write the README's badges into docs/assets/badges/. GitHub shows an image from
# another site through a proxy that gives up after about four seconds, and
# shields.io often takes longer, so a badge linked from there can show as a
# broken image. A file in the repository is served without that proxy. It also
# puts the newest release in the install command and file names of the README.
# Run it once a release's section is in CHANGELOG.md:
#
#   make badges
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
dir=docs/assets/badges
mkdir -p "$dir"

# The newest release is the first "## [x.y.z]" heading: "## [Unreleased]" has no
# digit after its bracket.
version=$(awk '/^## \[[0-9]/ { gsub(/[][]/, "", $2); print $2; exit }' CHANGELOG.md)
[ -n "$version" ] || { echo "CHANGELOG.md names no release" >&2; exit 1; }

# badge NAME SPEC writes shields.io's static badge SPEC (label-message-color,
# spaces as %20) to NAME.svg, whole or not at all.
badge() {
  tmp="$dir/$1.svg.tmp"
  curl -fsS --retry 3 --max-time 30 -o "$tmp" "https://img.shields.io/badge/$2.svg"
  # An error page in place of a badge must not replace the one there is.
  grep -q '<svg' "$tmp" || { echo "shields.io sent no SVG for $1" >&2; rm -f "$tmp"; exit 1; }
  mv "$tmp" "$dir/$1.svg"
}

# The release in duxt's sky blue, the rest in grey.
badge release "release-v$version-0369a1"
badge license "license-MIT-555"
badge demo "demo-ghcr.io-555"
badge runs-on "runs%20on-Linux%20x64%20and%20arm64-555"

# The README's alt text says the same, for a reader without images.
sed -i -e "s/alt=\"Release v[0-9][0-9.]*\"/alt=\"Release v$version\"/" README.md

# The install commands and the release's file names in the docs name the
# newest release too: each release's installer installs that release, so a
# command naming an older one would install the older one. The address has the
# v and the files' names do not.
sed -i -E \
  -e "s|du-xt/releases/download/v[0-9]+\.[0-9]+\.[0-9]+/|du-xt/releases/download/v$version/|g" \
  -e "s|du-xt-[0-9]+\.[0-9]+\.[0-9]+-|du-xt-$version-|g" \
  -e "s|^(# 1\. Install )v[0-9]+\.[0-9]+\.[0-9]+|\1v$version|" \
  README.md docs/full-disk.md
echo "wrote $dir: release v$version; the install commands of the docs name v$version"
