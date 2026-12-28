#!/usr/bin/env bash
# Prints the next version, or an empty one if nothing important was changed.
# Usage: release_info.sh <source folder> <app folder>
set -euo pipefail

src=$1 app=$2

# hash of everything that affects the binary, without docs and tests
hash=$(git -C "$src" ls-tree -r HEAD -- main.go go.mod go.sum internal pkg www \
  | grep -vE '(\.md|_test\.go)$' | sha256sum | cut -c1-16)

upstream=$(sed -nE 's/^\tapp\.Version = "([0-9.]+)"$/\1/p' "$src/main.go")
[ -n "$upstream" ] || { echo "can't find the go2rtc version" >&2; exit 1; }

old_hash=$(sed -nE 's/^hash=//p' "$app/.source" 2>/dev/null || true)
old_version=$(sed -nE 's/^version: //p' "$app/config.yaml")

version=
if [ "$hash" != "$old_hash" ]; then
  number=1
  if [ "${old_version%-hksv.*}" = "$upstream" ]; then
    number=$((${old_version##*-hksv.} + 1))
  fi
  version="$upstream-hksv.$number"
fi

echo "hash=$hash"
echo "upstream=$upstream"
echo "version=$version"
