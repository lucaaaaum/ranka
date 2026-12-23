# ranka

reliable nix multi-host flake.lock updater

ranka keeps a fleet of NixOS hosts on the same `flake.lock`. Run `ranka update` on any host, and the request travels through the fleet until it reaches the leader, which updates the lock, builds every host's system and sends each host its own, ready to switch to.

## Status

ranka is starting out. The `release/v0.1.0` branch holds the project's foundations: the flake, CI, the release workflow and a CLI that only answers `ranka version` and `ranka help`. [ROADMAP.md](ROADMAP.md) lists what comes next, open questions included.

## How it will work

1. Every node keeps in touch with the others, through a connection kept open or a ping every few seconds.
2. The user sets a hierarchy of nodes. Without one, the order in which the nodes connected to the network is the hierarchy.
3. `ranka update` on any node asks "am I the leader?". A node that is not passes the question on to the nodes it knows, breadth first, until it reaches the leader.
4. The leader updates `flake.lock`, builds every `nixosConfigurations.<host>` and tells each node, one by one, to update, sending it its built system.

## What ranka is not

- **A binary cache:** the leader builds and sends each system straight to its host.
- **A CI server, webhook or poller:** an update starts only when someone runs `ranka update`.
- **A scheduler:** to update every day, run `ranka update` from a systemd timer or anything else.
- **A replacement for `nixos-rebuild`:** the hosts stay ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still works by hand.

## Building it

*Just use nix*:

```sh
nix build .#ranka
```

`go build ./cmd/ranka` works too, as long as you have Go 1.27.

## Developing

`nix develop` (or direnv with `use flake`) gives Go, gopls and the rest of the tools. Run the tests with `go test ./...`, and `.github/scripts/coverage.sh` to measure the coverage CI requires.

Work for a version gathers in `release/vX.Y.Z` through pull requests; merging it into `main` tags the version and publishes the binaries.

## License

[MIT](LICENSE)
