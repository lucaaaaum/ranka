# Roadmap

## Foundations

### Releases

- [x] Release branches (`release/vX.Y.Z`, `hotfix/vX.Y.Z`) into `main`, the branch name being the version.
- [x] Nix flake with the Go dev shell and the `ranka` package (static binary).
- [x] CI on every PR: `nix build` on `x86_64-linux` and `aarch64-linux`, and the tests.
- [x] Lint on every PR: gofmt, go vet, golangci-lint and nixfmt.
- [x] Actions pinned to commits.
- [ ] Decide: how to keep the pinned actions up to date, since `main` only takes release branches and Dependabot opens its pull requests against one fixed branch.
- [x] Release rules check on PRs into `main` and `support/vN`.
- [x] Release workflow: version tag and binaries on merge.

### Tests

- [x] At least 90% code coverage, required by CI on every pull request and before every release.

### Program

- [x] `ranka version` and `ranka help`.
- [x] CLI on fang and logs on charmbracelet's log.
- [x] DDD layers (`domain`, `application`, `infra`).
- [x] Nix behind domain contracts: lock, hosts, build, sign, copy and activate.
- [x] `ranka node`: runs the machine's node.
- [x] `ranka keygen`: creates a node's key pair.
- [x] `ranka build`: builds every host's system on the local machine.

## Fleet

### Declaration

- [x] A NixOS module in ranka's flake, where the user declares the fleet: every node, its address and its public key.
- [x] Each node's roles in the module.
- [ ] Each node's score in the module.
- [x] The module generates, on each machine, a local TOML file that ranka reads.
- [x] The TOML file never holds a private key, only the path to the key file, which sops-nix can deliver.
- [x] The module runs ranka as a systemd service on every node.
- [x] Setting: no systemd service, only the package and the configuration.

### Roles

- [ ] King: decides to update and to roll back.
- [x] Builder: takes the order, builds every system and sends each node its own.
- [x] Peasant: passive, only receives updates.
- [x] Depot: keeps the system of every node, and sends it to a node that comes back while the builder is off.
- [x] Several depots, in the order the fleet declares them.
- [ ] Roles are capabilities declared per node, so one machine can be both king and builder.
- [ ] A fleet can have several kings, and any of them can run `ranka update` at any time.
- [ ] Decide: what `ranka update` does on a node that is not a king (refuse, or pass the request on to a king).

### Connections

- [x] Every node keeps in touch with the other nodes, on a connection kept open with heartbeats.
- [x] Setting: the interval between heartbeats.
- [ ] Setting: a ping every few seconds instead of a connection kept open, for the whole fleet.
- [x] `ranka status`: shows the state of the network and the connections of the node it runs on.
- [x] `ranka status` drawn with charmbracelet's lipgloss.
- [x] `ranka status` shows which nodes are updated, outdated or in the middle of an update, starting with the node it runs on.
- [x] `ranka nodes list`: lists every node and how many nodes each one is connected to.
- [x] `ranka nodes <node> list`: lists the nodes that node is connected to.

### Reading the state from other programs

- [x] `ranka status --json`: the same state, for scripts.
- [x] A local Unix socket, only to read, that sends the state as a line of JSON when a program connects and at every change, so any program can follow it without root and without polling.
- [x] Setting: the group that may read that socket; by default, none.

### Node order

- [ ] A score per node, set by the user; the highest comes first.
- [ ] Without scores, the order in which the nodes connected to the network.
- [ ] Ties broken by boot time, so a node that restarts on its own loses its place and a reboot of the whole fleet brings the original order back.
- [ ] Last tie broken by the node's fixed id (the hash of its public key), so two nodes never tie.
- [ ] Decide: what happens when the network splits (each side goes on with its own king, or only the side with the majority acts, which locks a fleet of two).

## Update

- [x] `ranka update`: orders an update from the machine's node, which passes it on to the builder.
- [x] `ranka publish`: sends the fleet the flake as it is in its repository, without updating the lock.
- [x] Setting: when the module's systemd timer updates the fleet, daily by default.

### Talking stick

- [ ] A king that starts an update takes the talking stick, and every other node stays quiet until the update completes.
- [x] A builder drops an order that arrives while an update is running.
- [ ] A `ranka update` that arrives while the stick is taken is dropped.
- [ ] Setting: wait for the stick instead of dropping the update.
- [ ] Decide: a deadline on the stick (a heartbeat from whoever holds it, freed when it stops), so a king that dies mid-update does not lock the fleet.
- [ ] Decide: who keeps the stick when two kings take it at the same time.

### Rounds

- [ ] Every update is a round with a growing number (a Lamport clock), with no global consensus.
- [ ] A round is the pair (number, king's id), so rounds started on both sides of a split still have an order.
- [ ] Every node keeps the highest round it has seen and the last round it applied.
- [ ] The king that takes the stick asks the other nodes for their highest round and uses the maximum plus one.
- [ ] A node refuses a round no greater than the last one it applied.
- [ ] A rollback is a new round that points to an older system.
- [ ] State on disk in `/var/lib/ranka` (`StateDirectory`), written atomically (temporary file and rename).

### Build

- [x] The builder fetches the flake's repository before every update and publication.
- [x] The builder updates the lock, one per update.
- [x] The builder commits and pushes the updated lock to the flake's repository.
- [x] Setting: not pushing the lock.
- [x] Setting: another URL for the flake's repository.
- [ ] Setting: the author and the message of the lock's commit.
- [x] The builder builds every `nixosConfigurations.<host>`.
- [x] The builder builds from its clone of the repository, so only Git needs to reach it.
- [x] The builder builds every system in a single `nix build`.
- [x] A publication uses the lock of the last update while the repository lacks it and its `flake.nix` and `flake.lock` have not changed since.
- [x] Nix never changes the lock during a build: a lock that misses an input is an error.
- [ ] Decide: several builders, one per architecture or in parallel.
- [ ] Decide: how ranka picks the builder (scores from the time real builds took, plus the hardware and architectures each node announces).

### Distribution

- [x] The builder sends each node its built system directly, through ranka's own network, without SSH and with no binary cache.
- [x] Each node activates the system it got (`nix-env -p /nix/var/nix/profiles/system --set` and `switch-to-configuration switch`).
- [ ] Each node checks the round before it activates, then records it.
- [ ] Whoever ordered the update learns how it went on every node.
- [x] `ranka status` tells a node whose update failed (not received, or not switched) from one that was left behind.
- [x] A transfer that goes silent for five minutes is cut, so a node that hangs never holds the update up.
- [x] A switch waits for one that a previous ranka started to end.
- [x] The fleet's flake keeps ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still updates a host by hand when ranka cannot.

### Catching up

- [ ] A node that reconnects compares the highest round its neighbours have seen with the last round it applied.
- [ ] A node that is behind asks any node for the signed order of the latest round, and applies only that one when it missed several.
- [ ] The system comes from the builder or from any node that already has the path in its store.
- [ ] Catching up is not a new round, so it needs no talking stick.
- [x] The builder, or else the first depot connected, sends a node that is behind the system of the last update.
- [x] Suppliers keep every system they hold as a garbage collector root.
- [ ] Remove the roots of hosts the flake no longer declares.

## Security

- [x] A key pair per node, always required.
- [x] Connections between nodes encrypted, and accepted only from the keys the fleet declares.
- [ ] Every order is signed by a king, and a node acts on it only when the signature belongs to a king of the fleet.
- [x] Nodes receive systems as untrusted clients of their store (`require-sigs`), so a supplier hands over only what a builder signed.
- [x] The builder signs what it builds (`nix store sign`) with its node key, and every node lists the builders' keys in `trusted-public-keys`.
- [ ] Secrets through sops-nix, decrypted only on the node that uses them.
