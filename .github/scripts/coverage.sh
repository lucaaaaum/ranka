#!/usr/bin/env bash
# Usage: coverage.sh [--require]
#
# Runs the tests and measures the coverage of every package. With --require,
# fails when it is below the minimum.
set -euo pipefail

readonly minimum=90

require=false
if [[ ${1:-} == --require ]]; then
  require=true
fi

profile=$(mktemp)
trap 'rm -f "$profile"' EXIT

go test -coverpkg=./... -coverprofile="$profile" ./...
total=$(go tool cover -func="$profile" | awk '/^total:/ { sub("%", "", $NF); print $NF }')

message="Coverage is $total%; the minimum is $minimum%."
echo "$message"
if [[ -n ${GITHUB_STEP_SUMMARY:-} ]]; then
  echo "$message" >> "$GITHUB_STEP_SUMMARY"
fi

if $require && awk -v total="$total" -v minimum="$minimum" 'BEGIN { exit !(total < minimum) }'; then
  echo "::error::$message" >&2
  exit 1
fi
