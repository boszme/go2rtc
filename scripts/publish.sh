#!/usr/bin/env bash
# Updates the app files for a new version. Run it in the root of the app branch.
# Usage: publish.sh <version> <go2rtc version> <source hash> <our commit> <go2rtc commit> <notes file>
set -euo pipefail

version=$1 upstream=$2 hash=$3 ours=$4 theirs=$5 notes=$6
app=go2rtc_hksv

sed -i -E "s/^version: .*/version: $version/" $app/config.yaml
sed -i -E "s/^ARG UPSTREAM_VERSION=.*/ARG UPSTREAM_VERSION=$upstream/" $app/Dockerfile
printf 'hash=%s\nours=%s\ntheirs=%s\n' "$hash" "$ours" "$theirs" > $app/.source

old=$(tail -n +2 $app/CHANGELOG.md)
{
  printf '# Changelog\n\n## %s\n\n' "$version"
  cat "$notes"
  printf '%s\n' "$old"
} > $app/CHANGELOG.md
