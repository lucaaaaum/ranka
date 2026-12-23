# Architecture

This file describes only what is implemented. What is planned is in [ROADMAP.md](ROADMAP.md).

## Program

`cmd/ranka` is the whole program so far: a CLI with no dependencies outside the standard library. `main` passes the arguments to `run` and exits with the status `exitCode` gives for its error. `run` answers two commands, `version` and `help`; with no command it prints the usage and fails, and an unknown command fails.

`ranka version` prints the version set at build time (`-X main.version=…`, which the Nix package sets to `dev`, or to the version on release tags), and otherwise the module version Go records.

## Packaging and releases

The flake exposes the `ranka` package (also the default), a static binary (`CGO_ENABLED=0`), and two shells: `default` for development and `ci` with only Go. Every pull request builds the package on `x86_64-linux` and `aarch64-linux` and runs the tests with at least 90% coverage. Merging a `release/vX.Y.Z` or `hotfix/vX.Y.Z` branch into `main` tags the version and publishes the binaries as a GitHub release.
