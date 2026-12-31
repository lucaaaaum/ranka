#!/usr/bin/env bash
# Usage: lint.sh
#
# Checks the formatting of the Go and Nix files, and runs go vet and
# golangci-lint, as configured in .golangci.yml.
set -euo pipefail

unformatted=$(gofmt -l cmd internal)
if [[ -n "$unformatted" ]]; then
  echo "::error::These files need gofmt: $unformatted" >&2
  exit 1
fi
go vet ./...
golangci-lint run ./...
git ls-files -z '*.nix' | xargs -0 nixfmt --check
