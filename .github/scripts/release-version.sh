#!/usr/bin/env bash
# Usage: release-version.sh <base branch> <head branch>
#
# Checks that merging <head branch> into <base branch> releases a valid
# version, and prints it as GitHub step outputs: the `version`, the `previous`
# release of the same line (where release notes start), and whether the
# release is the `latest`. The tags are read from the `origin` remote.
set -euo pipefail

base=$1
head=$2

fail() {
  echo "::error::$1" >&2
  exit 1
}

number='(0|[1-9][0-9]*)'
if [[ ! "$head" =~ ^(release|hotfix)/v$number\.$number\.$number$ ]]; then
  fail "$base only takes release/vX.Y.Z and hotfix/vX.Y.Z branches, not $head"
fi
kind=${BASH_REMATCH[1]}
major=${BASH_REMATCH[2]}
version=${head#*/}

case "$base" in
  main)
    line="v$number"
    latest=true
    ;;
  support/*)
    if [[ ! "$base" =~ ^support/v([1-9][0-9]*)$ ]]; then
      fail "support branches are named support/vN, for a major N of 1 or more, not $base"
    fi
    if [[ "$kind" != hotfix || "$major" != "${BASH_REMATCH[1]}" ]]; then
      fail "$base only takes hotfix/v${BASH_REMATCH[1]}.Y.Z branches, not $head"
    fi
    line="v$major"
    latest=false
    ;;
  *)
    fail "releases only go into main and support/vN, not $base"
    ;;
esac

tags=$(git ls-remote --tags --refs origin | sed 's|.*refs/tags/||')
previous=$(grep -E "^$line\.$number\.$number$" <<< "$tags" | sort -V | tail -n 1 || true)
if [[ -n "$previous" ]]; then
  highest=$(printf '%s\n' "$previous" "$version" | sort -V | tail -n 1)
  if [[ "$version" == "$previous" || "$highest" != "$version" ]]; then
    fail "$version must be greater than $previous, the latest release of its line"
  fi
fi

echo "version=$version"
echo "previous=$previous"
echo "latest=$latest"
