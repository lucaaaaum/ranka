# cmd/ranka: the program

`cmd/ranka` is the ranka CLI. It answers `ranka version`, which prints the build's version (`version.go`), and `ranka help`; with no command it prints the usage and fails, and an unknown command fails. `ranka update` and the node process are on the roadmap, and their design is in ARCHITECTURE.md.

- `main` holds a single statement: it passes `os.Args[1:]` and `os.Stdout` to `run` and exits with the status `exitCode` gives for the error, which it also reports on `os.Stderr`. Keep it that way, so every line but that one is covered by tests.
- `run` takes everything it needs from the process as parameters (arguments, writers, and functions such as `debug.ReadBuildInfo`), so the tests call it directly with fakes.
- Each new command is a `case` in `run` that calls a function of its own; once a command grows past a few lines, its logic moves to a package and `run` only wires it.
- The usage text lists every command, and the tests check it.

The tests in `main_test.go` cover every command, the missing and unknown command, `exitCode`, and the three sources of the version (set at build time, from the build info, and `(devel)` without build info).
