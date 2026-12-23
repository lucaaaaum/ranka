# Architecture

The sections up to [Design](#design) describe only what is implemented. [Design](#design) describes what is decided but not built yet; [ROADMAP.md](ROADMAP.md) lists every planned item, open questions included.

## Program

`cmd/ranka` is the whole program so far: a CLI with no dependencies outside the standard library. `main` passes the arguments to `run` and exits with the status `exitCode` gives for its error. `run` answers two commands, `version` and `help`; with no command it prints the usage and fails, and an unknown command fails.

`ranka version` prints the version set at build time (`-X main.version=…`, which the Nix package sets to `dev`, or to the version on release tags), and otherwise the module version Go records.

## Packaging and releases

The flake exposes the `ranka` package (also the default), a static binary (`CGO_ENABLED=0`), and two shells: `default` for development and `ci` with only Go. Every pull request builds the package on `x86_64-linux` and `aarch64-linux` and runs the tests with at least 90% coverage. Merging a `release/vX.Y.Z` or `hotfix/vX.Y.Z` branch into `main` tags the version and publishes the binaries as a GitHub release.

## Design

None of this is built yet. When a part is built, its text moves to a section above that describes the code.

### Fleet

The user declares the whole fleet in the flake, through a NixOS module that ranka's flake exposes: every node, its roles, its score and its public key. Building a node's system generates a local TOML file that ranka reads on that machine. The file lives in the Nix store, which anyone on the machine can read, so it never holds a private key, only the path to the key file sops-nix delivers.

### Roles

A node has one or more of three roles, declared as capabilities, so one machine can be king and builder at once:

- **King:** decides to update and to roll back. A fleet can have several, and any of them can run `ranka update` at any time, for example from a systemd timer on more than one machine.
- **Builder:** takes the king's order, builds every `nixosConfigurations.<host>` and sends each node its own system.
- **Peasant:** passive; it only receives updates.

### Node order

When ranka has to rank nodes, the node with the highest score the user set comes first. Without scores, the order is the one in which the nodes connected to the network. Ties are broken by boot time, on purpose: a node that restarts on its own is unstable and loses its place, and a reboot of the whole fleet brings the original order back. The last tie is broken by the node's fixed id, the hash of its public key, so two nodes never tie.

### Talking stick

A king that starts an update takes the talking stick. Every other node stays quiet until that update completes, so a builder never gets a second order while one is running. A `ranka update` that arrives while the stick is taken is dropped; a setting makes it wait instead.

### Rounds

Every update is a round. Rounds are numbered like a Lamport clock, with no global consensus: every node keeps the highest round it has seen and the last round it applied, and the king that takes the stick asks the other nodes for their highest round and uses the maximum plus one. A round is the pair (number, king's id), so rounds started on both sides of a split network still have an order.

A node refuses a round no greater than the last one it applied, which stops an old order from being replayed. A rollback is therefore not a step back but a new round that points to an older system.

Each node keeps this state in `/var/lib/ranka` (systemd's `StateDirectory`). On an order it checks the round, activates the system, and only then records the round, writing to a temporary file and renaming it so the state is never half written.

### Update

1. A king takes the stick and gets the round's number.
2. The king updates `flake.lock`, one per round, and sends the flake straight to the builder.
3. The builder builds every `nixosConfigurations.<host>`.
4. The builder sends each node its built system directly with `nix copy --to ssh://`, with no binary cache, along with the king's signed order.
5. Each node checks the order and the round, sets the system profile (`nix-env -p /nix/var/nix/profiles/system --set`) and runs `switch-to-configuration switch`.

ranka uses only Nix itself: no Colmena, no binary cache, no CI server, webhook or polling, and no scheduler of its own. The fleet's flake keeps ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still updates a host by hand when ranka cannot.

### Catching up

A node that was off during a round comes back behind. When it reconnects, it compares the highest round its neighbours have seen with the last round it applied. If it is behind, it asks any node for the signed order of the latest round, and applies only that one when it missed several; the system comes from the builder or from any node that already has the path in its store. Since the order is signed by a king, it does not matter who delivers it. Catching up is not a new round, so it needs no talking stick.

### Security

Telling a node to switch systems amounts to root on it, so every node has a key pair, always. Every order is signed by a king, and a node acts on it only when the signature belongs to a king declared in the fleet. The builder signs what it builds with `nix store sign`, and every node lists the builders' keys in `trusted-public-keys`, so it accepts only systems a builder of the fleet made. Secrets go through sops-nix and are decrypted only on the node that uses them.
