# cmd/ranka: the program

`cmd/ranka` is the ranka CLI, on cobra and fang. It answers `ranka version` (`version.go`), `ranka update` (`update.go`), `ranka publish` (`publish.go`), `ranka status` (`status.go`), `ranka nodes` (`nodes.go`), `ranka build` (`build.go`), `ranka node` (`node.go`), `ranka keygen` (`keygen.go`) and the help and completion that cobra and fang bring.

- `main` holds a single statement: it passes what it takes from the process to `run` and exits with the status `exitCode` gives for the error, which fang has already reported. Keep it that way, so every line but that one is covered by tests.
- `run` takes everything it needs from the process as parameters (context, arguments, writers, and the function that runs programs), so the tests call it directly with fakes. It is also where the services are made and handed to the commands.
- Each command has its own file, with a function that takes the contracts it needs and returns a `*cobra.Command`. A command only parses its arguments, calls a use case of `internal/application` and prints the result.
- Results go to `cmd.OutOrStdout()`, through `charm.land/lipgloss/v2`'s `Fprintln` when they are styled, with the colors of `charm.land/tone`, as fang's help; logs go to stderr, through `charm.land/log/v2`.

The tests in `main_test.go` run every command through `run`, the missing and unknown command included, with a fake in place of Nix.
