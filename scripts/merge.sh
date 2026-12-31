#!/usr/bin/env bash
# Merges the latest go2rtc release into our changes. Run it inside the source code folder.
# The result is not pushed, so our branch keeps only our own changes.
# Prints both commits.
# Usage: merge.sh <file with the previous commits>
set -euo pipefail

prev=$1
repo=${UPSTREAM_REPO:-https://github.com/AlexxIT/go2rtc}

git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"

ours=$(git rev-parse HEAD)

# only final versions like v1.11.0
tag=$(git ls-remote --tags --refs "$repo" | sed -nE 's#^.*refs/tags/(v[0-9]+\.[0-9]+\.[0-9]+)$#\1#p' | sort -V | tail -n 1)
[ -n "$tag" ] || { echo "can't find the latest go2rtc release" >&2; exit 1; }
git fetch --quiet --no-tags "$repo" "refs/tags/$tag"
theirs=$(git rev-parse 'FETCH_HEAD^{commit}')

# never go back if the previous version already had this release and something newer
old=$(sed -nE 's/^theirs=//p' "$prev")
if [ -n "$old" ]; then
  git fetch --quiet --no-tags "$repo" "$old"
  if git merge-base --is-ancestor "$theirs" "$old"; then
    theirs=$old
  fi
fi

echo "go2rtc release $tag, using $theirs" >&2
git merge --no-edit -m "Merge go2rtc $tag" "$theirs" >&2

echo "ours=$ours"
echo "theirs=$theirs"
