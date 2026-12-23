# Roadmap

## Foundations

### Releases

- [x] Release branches (`release/vX.Y.Z`, `hotfix/vX.Y.Z`) into `main`, the branch name being the version.
- [x] Nix flake with the Go dev shell and the `ranka` package (static binary).
- [x] CI on every PR: `nix build` on `x86_64-linux` and `aarch64-linux`, and the tests.
- [x] Release rules check on PRs into `main` and `support/vN`.
- [x] Release workflow: version tag and binaries on merge.
- [ ] Decide: how ranka runs on each node (a NixOS module with a systemd service, as lum and modlet have, or something else).

### Tests

- [x] At least 90% code coverage, required by CI on every pull request and before every release.

### Program

- [x] `ranka version` and `ranka help`.

## Nodes

### Connections

- [ ] Every node keeps in touch with the other nodes.
- [ ] Decide: a connection kept open, or a ping every few seconds.
- [ ] Decide: how a node learns which nodes exist (a list in the flake, the network it is on, Tailscale…).

### Hierarchy

- [ ] Hierarchy of nodes set by the user.
- [ ] Without a hierarchy set by the user, the order in which the nodes connected to the network.
- [ ] Decide: how every node agrees on that order when it was not set by the user.

### Leader

- [ ] The leader is the first node of the hierarchy that is alive.
- [ ] Decide: how every node reaches the same answer to "who is the leader?".
- [ ] Decide: what happens when the network splits and each side sees a different leader (two updates at once).

## Update

### Request

- [ ] `ranka update` on any node that has the CLI.
- [ ] A node asks itself whether it is the leader; if not, it passes the request on to the nodes it knows, which do the same, breadth first, until it reaches the leader.
- [ ] Decide: an id on each request, so the search never loops and a node ignores a second update while one is running.

### Build

- [ ] The leader updates `flake.lock`.
- [ ] The leader builds every `nixosConfigurations.<host>`.
- [ ] Decide: where the `flake.lock` the leader writes goes, so the next leader starts from the same one.

### Distribution

- [ ] The leader tells the nodes one by one to update, and sends each its built system directly (`nix copy --to ssh://`), with no binary cache.
- [ ] Each node activates the system it got (`nix-env -p /nix/var/nix/profiles/system --set` and `switch-to-configuration switch`).
- [ ] The fleet's flake keeps ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still updates a host by hand when ranka cannot.
- [ ] Decide: how a node that was off during an update notices it is behind and gets the new system when it comes back.

## Security

- [ ] Decide: how nodes authenticate each other (a key per node, or the SSH keys and Tailscale already in place), since telling a node to switch systems amounts to root on it.
- [ ] Decide: whether a node accepts `nix copy` only from trusted nodes, or only signed store paths.
