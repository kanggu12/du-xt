#!/bin/sh
# Run a command on a copy of this repository, in a container that is gone after. For
# everything that deletes files: a fault then reaches the copy and nothing else.
#
#   scripts/throwaway.sh                         the tests that delete
#   scripts/throwaway.sh --mounts                the same with those that mount something
#   scripts/throwaway.sh go test ./internal/...  any other command
#
# Files that git ignores stay behind, but for the folders named in ALSO. IMAGE is another image
# to run it in, which has Go: the image of Go itself is Debian, and the command is root there.
#
# The container gets no folder of this machine, not even to read, and no more rights than
# Docker gives by itself. With --mounts it may also make namespaces, in which a test mounts
# what only the test sees, and lock its own files as chattr +i does. Without, those tests are
# skipped.
# What Go fetched stays in the volumes duxt-go-mod and duxt-go-cache.
set -eu
cd "$(dirname "$0")/.."
calls=builtin
locks=
if [ "${1-}" = --mounts ]; then calls=unconfined; locks=--cap-add=LINUX_IMMUTABLE; shift; fi
[ $# -gt 0 ] || set -- go test -race -count=1 -tags throwaway ./internal/machine/files ./internal/engine/remove ./internal/front/...
version=$(sed -n 's/^toolchain go//p' go.mod)
files=$(mktemp)
trap 'rm -f "$files"' EXIT
# The files as they are now, also those not yet added. What was deleted and not yet committed
# is left out.
{
  git ls-files -co --exclude-standard
  for d in ${ALSO-}; do find "$d" -type f; done
} | while IFS= read -r f; do if [ -e "$f" ] || [ -L "$f" ]; then printf '%s\n' "$f"; fi; done > "$files"
tar -c -T "$files" | docker run --rm -i \
  --security-opt no-new-privileges --security-opt "seccomp=$calls" ${locks:+"$locks"} --memory 8g --pids-limit 4096 \
  -v duxt-go-mod:/go/pkg/mod -v duxt-go-cache:/root/.cache -e DUXT_THROWAWAY=1 \
  "${IMAGE:-golang:$version-bookworm}" \
  sh -c 'mkdir /src && cd /src && tar -x && git init -q . && exec "$@"' sh "$@"
