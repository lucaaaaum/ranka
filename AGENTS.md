# AGENTS.md

This file provides guidance to coding agents working with code in this repository.

## Project

ranka is a single Go binary that keeps a fleet of NixOS hosts on the same `flake.lock`. The fleet is declared in the flake. Today a builder builds every `nixosConfigurations.<host>` and sends each node its system, any node can order an update, and the others only receive. The design adds kings, which decide to update or roll back, a talking stick, which keeps every other node quiet until an update completes, and numbered rounds, signed by a king, that a node applies only once; none of these exist yet, so check ARCHITECTURE.md before assuming they do. ranka uses no binary cache, no CI server, webhook or polling, and does no scheduling of its own: the NixOS module's systemd timer does it. [ARCHITECTURE.md](ARCHITECTURE.md) has the whole design.

Every behavior a user could reasonably want another way is configurable, but ships with a default good enough that an ordinary user never has to touch it. When a behavior is decided, pick that default first, and add the setting that changes it to the roadmap when it is not built at once.

[ROADMAP.md](ROADMAP.md) lists what will be done, one line per item, with no explanations; questions still open are `Decide:` items, and only the user closes them. [ARCHITECTURE.md](ARCHITECTURE.md) describes what is implemented, and, in its Design section, what is decided but not built yet.

After every code change, reread ARCHITECTURE.md and ROADMAP.md and bring them in line with the code:

- Update ARCHITECTURE.md wherever the change adds, alters or removes something it describes; when the change builds something from its Design section, move that text to the section that describes the code, and update this file, or the nested `AGENTS.md` or skill that holds it, when the change affects a convention.
- When the change ships a roadmap item, check it (`- [x]`) instead of removing it. Remove an entry only when it is dropped for good and will never be implemented.

## Where the conventions live

This file holds what applies to every change. The rest lives in an `AGENTS.md` inside the directory it concerns, and in skills under `.agents/skills/`, so an agent reads it only when it works there. Agents that load nested `AGENTS.md` files on their own will find them as they open files; if yours does not, read the one for a directory before changing anything under it.

| File | What it holds |
|---|---|
| `cmd/ranka/AGENTS.md` | The program: its commands, how `main` and `run` are shaped, and what the tests cover. |
| `internal/AGENTS.md` | The DDD layers, and how the code reaches Nix. |
| `nix/AGENTS.md` | The flake's shells, its package, its NixOS module and its pinned inputs. |
| `.agents/skills/release/SKILL.md` | Branches, versions, CI and the release workflow. |

The skills follow the open [Agent Skills](https://agentskills.io) format. `.claude/skills/` only links to them, for Claude Code, which does not read `.agents/skills/`; `.gemini/settings.json` only tells Gemini CLI to read `AGENTS.md`. Keep every instruction in the neutral files.

## Environment and commands

The dev environment is a Nix flake loaded through direnv (`use flake`); `nix/AGENTS.md` describes its shells and package.

```bash
go run ./cmd/ranka help
go build ./...
go vet ./...
.github/scripts/lint.sh            # gofmt, go vet, golangci-lint and nixfmt, as CI runs them (nix develop .#lint)
go mod tidy && go mod vendor       # after changing a dependency; vendor/ is committed
go test ./...
.github/scripts/coverage.sh       # run the tests and measure the coverage (--require fails below the minimum)
nix build .#ranka                  # build the static ranka binary into result/
nix build .#checks.x86_64-linux.nixos-module  # boot nodes in virtual machines
nix build .#checks.x86_64-linux.update        # update two of them from end to end
git ls-files -z '*.nix' | xargs -0 nixfmt  # format the Nix files
```

### Tests

Tests use the standard library only (table-driven, no assertion library) and live next to the code they cover, in `<file>_test.go`, so unexported functions are tested directly. Run them with `go test ./...`, or `go test ./path/to/pkg -run TestName` for a single test.

- Every program's `main` only calls `run` with what it takes from the process (`os.Args`, `os.Stdout`, a context) and exits with its error, so the tests call `run` and the whole program is covered. `run` returns errors instead of calling `log.Fatal` or `os.Exit`, and stops when its context ends.
- `.github/scripts/coverage.sh` measures the coverage of every package across all the tests. The minimum is 90%, held by that script: CI fails every PR below it, and the release workflow checks the merged commit again before tagging. Cover a new behavior with tests in the same PR, error paths included.
- Tests never touch a real fleet: no SSH, no `nix` calls, no network outside the loopback. Take what talks to the outside world as plain function parameters, so the tests pass fakes.

### Branches

Work for a version gathers in `release/vX.Y.Z`, branched from `main`, through ordinary PRs; urgent fixes go in `hotfix/vX.Y.Z`. Never bump a version by hand: the branch name is the version. The `release` skill (`.agents/skills/release/SKILL.md`) has the whole flow.

## Code style

- **Clarity over comments.** Avoid writing code comments as much as you possibly can. Make the code explain itself through names, small functions and plain control flow. Before adding a comment, check whether a better name or a clearer structure would make it unnecessary.
- **Comments explain *why*, never *how*.** When a comment is truly needed, it records the reason behind a decision that the code cannot show on its own: a standard being followed, a constraint, or a non-obvious trade-off. Never write a comment that describes what the code does or how it works: if the code needs that, it is not clear enough, and adding a comment instead of fixing the design is sloppy design. Exported Go doc comments are the one other case, and they too state what the API promises and why, not how it is implemented. Keep comments short and true when the code changes, and never leave commented-out code, TODOs or notes about the change history.
- **`Id`, never `ID`**, in the identifiers we write (`NodeId`, `RequestId`, `nodeId`).
- **Production code never knows tests exist.** Write code that is testable by design, for example by taking its dependencies as plain function parameters, but never shape it, name it or comment it around tests. Do not wrap parameters in a struct just to inject them; pass the functions directly.
- **Order functions and methods by call order, depth first.** A function comes right before the functions it calls, in the order it calls them, and each callee is followed by its own callees before the caller's next callee. If A calls B and D, and B calls C, the order in the file is A, B, C, D. A function called from several places goes after its first caller in that order.

## Examples and test data

In comments, documentation, examples and tests, use fictional names or historical figures (Machado de Assis, Ada Lovelace…), never real names of contributors, users or other living private people. This applies to host names, usernames and any personal data in fixtures as well.
