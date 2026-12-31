# ranka

reliable nix multi-host flake.lock updater

ranka keeps a fleet of NixOS hosts on the same `flake.lock`. Run `ranka update` on a host allowed to start updates, and ranka updates the lock, builds every host's system and sends each host its own, ready to switch to.

## Status

ranka is starting out, but it already updates a fleet. Its CLI has `ranka update`, which updates the lock and then the whole fleet, `ranka publish`, which sends the fleet the flake as it is in its repository, `ranka status` and `ranka nodes`, which show the nodes, how they are connected and which are updated, `ranka build`, which builds every host of a flake on the local machine, `ranka keygen`, which creates a node's key pair, and `ranka node`, which runs the machine's node. A NixOS module declares the fleet and runs `ranka node` on every host. There are no kings, rounds or signed orders yet: any node of the fleet can start an update. [ROADMAP.md](ROADMAP.md) lists what comes next, open questions included.

## How it will work

1. The whole fleet is declared in the flake: every node, its roles, its score and its public key.
2. Each node is a king (it decides to update or roll back, and there can be several), a builder (it builds the systems and sends them out), a depot (a machine that is always on, which keeps every system and hands it to a node that comes back while the builder is off), a peasant (it only receives updates), or more than one of these.
3. A king that runs `ranka update` takes the talking stick, and every other node stays quiet until the update completes.
4. The king updates `flake.lock` and sends the flake to the builder, which builds every `nixosConfigurations.<host>` and sends each node its system with the king's signed order.
5. A node that was off catches up when it comes back, asking any other node for the order it missed.

[ARCHITECTURE.md](ARCHITECTURE.md) has the whole design.

## What ranka is not

- **A binary cache:** the leader builds and sends each system straight to its host.
- **A CI server, webhook or poller:** an update starts only when someone runs `ranka update` or `ranka publish`.
- **A scheduler:** the NixOS module updates the fleet every day through a systemd timer, which `services.ranka.updateSchedule` changes or turns off. Without the module, run `ranka update` from anything else.
- **A replacement for `nixos-rebuild`:** the hosts stay ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still works by hand.

## Trying it on a fleet

1. Create each node's key with `ranka keygen <file>`, which prints the public key. Deliver the file to its host, with sops-nix for example.
2. Add ranka to the flake's inputs and `ranka.nixosModules.default` to every host.
3. Declare the fleet in `services.ranka`, as [ARCHITECTURE.md](ARCHITECTURE.md#nixos-module) shows, with one node as the builder and the flake it builds, and switch every host. When the builder is not always on, make a machine that is, such as a server, a `depot`, so a node that was off during an update still gets it.
4. Let root on the builder clone and push to the flake's repository, for example with a deploy key that can write, since the builder builds from its own clone and each update commits its `flake.lock` there. Declare the repository's host key too, as `programs.ssh.knownHosts` does, since ranka never answers a question about an unknown host. `services.ranka.pushLock = false` turns the push off.
5. Run `sudo ranka status` on any host to see which nodes it is connected to and, from the first update on, which are updated.
6. Run `sudo ranka update` on any host. `journalctl -u ranka` on the builder shows the update, and on each host, its switch. From then on the fleet updates every day; set `services.ranka.updateSchedule` to change that.
7. After changing the configuration alone, push it to the flake's repository and run `sudo ranka publish` on any host: every host gets it with the lock that is there.

## Reading the state from other programs

ranka gives the state of the fleet to any program of the machine, such as a status bar, as JSON: once with `sudo ranka status --json`, or at every change through `/run/ranka-status.sock`, which the users of `services.ranka.statusGroup` may read without root. A button that updates the fleet can run `pkexec ranka update`, which asks for the password. [ARCHITECTURE.md](ARCHITECTURE.md#other-programs) has the format.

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
