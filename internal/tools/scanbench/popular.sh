#!/bin/sh
# Fetch the repositories in popular.txt into DIR/<set>/<owner>_<repo>.
# Usage: popular.sh DIR
set -eu
list="$(dirname "$0")/popular.txt"
export GIT_TERMINAL_PROMPT=0 GIT_LFS_SKIP_SMUDGE=1

fetch() {
  dir="$1/$2/$(echo "$3" | tr / _)"
  mkdir -p "$dir"
  git -C "$dir" init -q
  git -C "$dir" fetch -q --depth 1 "https://github.com/$3" "$4"
  git -C "$dir" -c core.hooksPath=/dev/null -c advice.detachedHead=false checkout -q FETCH_HEAD
}

grep -v '^#' "$list" | {
  pids=""
  while read -r set repo commit; do
    fetch "$1" "$set" "$repo" "$commit" &
    pids="$pids $!"
  done
  for pid in $pids; do wait "$pid"; done
}
