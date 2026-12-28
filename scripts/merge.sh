#!/usr/bin/env bash
# Merges the latest go2rtc into our changes. Run it inside the source code folder.
# The result is not pushed, so our branch keeps only our own changes.
# Prints both commits.
set -euo pipefail

git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"

ours=$(git rev-parse HEAD)
git fetch --quiet --no-tags https://github.com/AlexxIT/go2rtc master
theirs=$(git rev-parse FETCH_HEAD)

git merge --no-edit -m "Merge go2rtc master" "$theirs" >&2

echo "ours=$ours"
echo "theirs=$theirs"
