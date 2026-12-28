#!/usr/bin/env bash
# Prints release notes. Run it inside the source code folder.
# Usage: notes.sh <our commit> <go2rtc commit> <file with the previous commits>
set -euo pipefail

ours=$1 theirs=$2 prev=$3
old_ours=$(sed -nE 's/^ours=//p' "$prev" 2>/dev/null || true)
old_theirs=$(sed -nE 's/^theirs=//p' "$prev" 2>/dev/null || true)
paths=(main.go go.mod internal pkg www)

exists() { [ -n "$1" ] && git cat-file -e "$1^{commit}" 2>/dev/null; }

if exists "$old_ours"; then
  changes=$(git log --no-merges --format='- %s' -n 30 "$old_ours..$ours" "^$theirs" -- "${paths[@]}")
  [ -z "$changes" ] || printf 'Our changes:\n\n%s\n\n' "$changes"
else
  printf 'First version. See [all changes](https://github.com/boszme/go2rtc/blob/%s/CHANGELOG-tapo-hksv.md).\n\n' "$ours"
fi

if exists "$old_theirs"; then
  changes=$(git log --no-merges --format='- %s' -n 30 "$old_theirs..$theirs" -- "${paths[@]}")
  [ -z "$changes" ] || printf 'Changes in go2rtc:\n\n%s\n\n' "$changes"
fi

printf 'Built from our [%s](https://github.com/boszme/go2rtc/commit/%s) and go2rtc [%s](https://github.com/AlexxIT/go2rtc/commit/%s).\n' \
  "${ours:0:8}" "$ours" "${theirs:0:8}" "$theirs"
