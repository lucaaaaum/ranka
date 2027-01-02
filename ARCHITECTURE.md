# Architecture

The sections up to [Design](#design) describe only what is implemented. [Design](#design) describes what is decided but not built yet; [ROADMAP.md](ROADMAP.md) lists every planned item, open questions included.

## Program

`cmd/ranka` is a CLI built with cobra and fang, which styles the help and the errors. `main` passes the arguments, the outputs and the function that runs programs to `run`, and exits with the status `exitCode` gives for its error. `run` wires the services to the commands and stops them on SIGINT or SIGTERM. With no command ranka prints the help; an unknown command fails. Logs go to stderr through charmbracelet's log, so stdout holds only a command's result.

`ranka version` prints the version set at build time (`-X main.version=…`, which the Nix package sets to `dev`, or to the version on release tags), and otherwise the module version Go records.

`ranka build [flake]` builds the system of every host the flake declares, all at once, on the local machine, and prints each host with its store path. It prints nothing when one fails. It sends and activates nothing, and does not touch `flake.lock`.

`ranka keygen <file>` writes a new Ed25519 private key, readable only by its owner, and prints the public key the fleet declares. It never replaces a file.

`ranka update` orders an update of the whole fleet from this machine's node, and returns once the node accepts the order, not when the update is done. The [Update](#update) section tells what follows.

`ranka publish` sends the whole fleet the flake as it is in its repository, for a change in the configuration alone: it is `ranka update` without updating `flake.lock` and without pushing anything. A change reaches the fleet only once it is pushed to the repository.

`ranka status` shows the fleet as this machine's node sees it: whether it is connected to all the other nodes and whether every system is up to date, then each node's role, address, connection and for how long, and the state of its system, the node it runs on first, in a table drawn with lipgloss, whose colors go away when the output is not a terminal or `NO_COLOR` is set. A node never seen since ranka started has been disconnected since then. The system is one of these, as [Who is updated](#who-is-updated) tells: `building`, `sending`, `receiving` or `switching` while an update runs, and otherwise `updated`, `outdated`, `failed` or `unknown`. Like `ranka update`, it needs root; it fails at once when the node is not running. `--json` prints the same as [other programs](#other-programs) read.

`ranka nodes list` shows how the nodes are connected among themselves: how many nodes each one is connected to, and which ones it is not. `ranka nodes <node> list` lists the nodes that node is connected to. Both come from what each node told this machine's node, so they are unknown for a node that is not connected to it. They need root, as `ranka status` does.

`ranka node` runs the machine's node until it is stopped. It reads the configuration and the private key, checks that the key is the one the fleet declares for this node, and keeps in touch with the other nodes. It logs those that join and leave, takes orders and carries out updates. It must run as root, which switching systems requires.

## Layers

`internal/` follows DDD, as in lum: `domain` holds value objects and contracts, `application` the use cases, and `infra` the implementations that talk to the outside world.

## Nix

`internal/domain/nix` states what ranka needs from Nix as three contracts: `FlakeService` (write an updated lock, list the hosts, build a host's system), `StoreService` (sign a path, send it to another machine along with everything it depends on, and receive one) and `SystemService` (activate a system, and tell which one runs). Flakes, hosts and store paths are value objects, checked when they are read, so no name can turn into a Nix option, an SSH option or a path outside the store.

`internal/infra/nix` fulfills all three with the Nix CLI, and is the only package that runs it. Nix's progress and errors go straight to stderr. When its context ends, a running program gets SIGTERM and ten seconds to stop.

The builder signs every system it builds, and all it depends on, before it sends any: see [Signatures](#signatures).

The switch runs in a transient systemd unit, `ranka-switch`, since it may restart ranka's own service, which would kill a switch that ran inside it. When a switch that a previous ranka started is still running, the next one waits for it to end, since two switches must never run at once.

## Configuration

`ranka node` reads a TOML file, `/etc/ranka/ranka.toml` unless `--config` gives another. The [NixOS module](#nixos-module) generates it. Unknown keys and invalid values stop it, all reported at once.

```toml
node = "ada"                     # this machine, one of the nodes below
key_file = "/run/secrets/ranka"  # its private key, in PKCS #8 PEM
listen = ":7265"                 # default
heartbeat_interval = "15s"       # default, at least 1s; the same in the whole fleet
flake = "github:machado/fleet"   # what the fleet is built from; only the builder needs it, on a branch of a Git repository
push_lock = true                 # default; commit the updated lock to the flake's repository
repository = "https://…"         # another URL for the flake's repository; by default, taken from flake
state_dir = "/var/lib/ranka"     # default
socket = "/run/ranka/ranka.sock" # default; where the other commands reach the node
status_socket = "/run/ranka-status.sock" # default; where other programs read the state
status_group = "wheel"           # who may read it besides root; by default, nobody

[[nodes]]
name = "ada"                     # its host in nixosConfigurations
address = "ada.example.org:7265"
public_key = "…"                 # what ranka keygen printed
roles = ["builder"]              # default none; "builder" (one at most) and "depot"

[[nodes]]
name = "machado"
address = "machado.example.org:7265"
public_key = "…"
```

A node's id is the SHA-256 of its public key.

## Update

`internal/application/updates` holds a node's part in an update:

1. `ranka update` or `ranka publish` reaches the machine's node through a Unix socket (`internal/infra/control`), which only root can write to, and which `ranka status` and `ranka nodes` use too. Any node takes the order.
2. The node passes it on to the builder through the network, or carries it out when it is the builder. Without a builder, or with it unreachable, the order fails. A builder already carrying one out drops it.
3. The builder clones the flake's repository and builds from that clone, at the commit it got (`git+file://…?rev=…&shallow=1`), whatever Nix has in its cache, so only Git needs to reach the repository. If that fails, the order does too. For an update, it then writes the flake's lock, with the latest version of every input, to `flake.lock.new` in the state directory.
4. The builder builds every `nixosConfigurations.<host>` in a single `nix build`, so Nix shares the work among them. An update builds with the lock it just wrote. A publication builds with the committed lock, unless the state directory still holds the lock of the last update, which happens when that lock never reached the repository (`push_lock = false`, or a refused push): then it builds with that one, so a publication does not take the fleet back to older inputs. That lock only counts while the `flake.nix` and `flake.lock` in the repository are the ones it was made from, whose digests are in `flake.lock.origin`, next to it. Otherwise, or when its origin is unknown, the committed lock is used, which may have older inputs, and a warning says so. Nix may never change the lock while it builds, so a lock that misses an input of the flake is an error. If a build fails, no node gets anything and the repository keeps its lock.
5. For an update, the builder keeps the lock as `flake.lock` in the state directory, now that every system is built, so a lock that breaks a build is never used again. It then commits the lock to the repository and pushes it, if it changed, and then removes it from the state directory. It never forces: when someone pushed during the build, the push is refused and the next update tries again. Failing to push is logged, and the update goes on.
6. The builder sends each node its system, all at once, then tells it to switch. A node out of reach is left behind until the next update or publication, without stopping the others.
7. Each node makes the system its profile and switches to it. It takes systems only from the builder and the depots. The builder switches last, since that may restart ranka.

Each node tells the others when the system of the last update failed to reach it or to switch, so `ranka status` shows `failed` rather than `outdated` for it; the error itself is only in the logs. A supplier that could not add a system to a node's store, as when the node refused it for lacking a valid signature, tells that node so. A node forgets this when it restarts.

### Who is updated

The builder keeps the systems of the last update that built, one per host, in `systems.json` in the state directory, which it replaces at once and syncs to disk. A node is updated when it runs (`/run/current-system`) the one built for it, and outdated when it runs any other: it was out of reach, its switch failed, or someone switched it by hand. It says nothing about newer versions of the flake's inputs.

`internal/application/nodes` has every node report to all the others which system it runs, which nodes it is connected to and what it is doing for an update, when a node joins or leaves, when what it does changes, and, checking every 10 s, when its system changed without ranka. The builder's reports also carry the systems of the last update. So any node can tell the state of the whole fleet at once, without asking. What it last heard from a node that left still counts, unless that node was in the middle of an update. The state is unknown when there was no update since the builder began to keep the systems, or when the node has not reported, as one that runs v0.1.0.

### Depots

A node with the `depot` role, such as a server that is always on, keeps the system of every node, so a node that was off while the builder was on, as a laptop may be, still gets its own when the builder is off. On every update or publication, the builder sends each depot, besides its own system, the system of every other host, and tells it to keep them. A depot takes that only from the builder, and keeps each host's latest system as a link in `/nix/var/nix/gcroots/ranka/<host>`, so collecting garbage never removes it. The builder keeps every system it builds the same way.

The builder and the depots are the suppliers, and a node takes streams and systems from any of them. A supplier sends the system of the last update to every node that is connected, outdated and doing nothing, once per connection, so a node whose switch failed is not sent it again and again. The builder does it when it is not updating. A depot does it only when no supplier before it is connected to it: the builder first, then the depots in the order the fleet declares them. A depot also saves the systems of the last update, which it learns from the builder's reports, in its own `systems.json`, and tells them in its reports, so the other nodes know who is updated while the builder is away.

### Sending a system

A system travels through ranka's own network, so no node needs an SSH server. The builder runs `nix copy` to a temporary socket, whose bytes go through a [stream](#network) to the other node, which hands them to its Nix daemon: the builder's Nix sees the other store as a local one, and sends only what it lacks. A node accepts streams from the builder and the [depots](#depots) alone. A transfer through which nothing passes for five minutes is cut, so a node that hangs never holds the update up for good: it is left behind, as one out of reach.

### Signatures

The builder signs every system it builds, and everything it depends on, with `nix store sign` and its own node key, which Nix reads as `ranka-<builder>` once ranka writes it in Nix's format to `signing.key` in the state directory, readable by root alone. The NixOS module adds `ranka-<builder>:<public key>` to `extra-trusted-public-keys` on every node. A node hands the streams it receives to `nix-daemon --stdio` run as `nobody`, which passes them on to the machine's own daemon. That daemon never trusts such a user, so, with `require-sigs`, it adds only paths signed by a trusted key, whatever the sender asks. So a depot, or anyone who takes its place, can only hand over what a builder signed. The module requires `require-sigs` and `nobody` among `allowed-users`. A system that fails to sign stops the order before anything is sent.

The repository comes from the flake's reference: `github:machado/fleet` is fetched from and pushed to `git@github.com:machado/fleet.git`, and `git+ssh`, `git+https` and `git+file` ones to their own URL, on the branch the reference names. A flake that is not in a Git repository, or is pinned to a commit, has none, and a builder refuses to start with it. With `repository` set, the builder fetches, builds and pushes there instead, a mirror for example. `internal/infra/git` fulfills the `FlakeRepository` contract with the Git CLI, which authenticates as root on the builder does.

## Other programs

Any program of the machine can follow the state of the fleet through a Unix socket, `/run/ranka-status.sock`, which root and the group `status_group` may read. ranka writes a line of JSON as soon as a program connects, and another at every change, so nobody has to poll. `ranka status --json` prints the same line once. This is one, spread over several lines:

```json
{
  "nodes": [
    {
      "name": "ada",
      "self": true,
      "roles": ["builder"],
      "address": "ada.example.org:7265",
      "connected": true,
      "since": "2026-12-23T10:00:00Z",
      "system": "updated",
      "activity": null,
      "peers": ["machado"]
    }
  ]
}
```

- The node the program talks to comes first, the only one with `self`.
- `since` is when `connected` last changed, or when ranka started.
- `system` is `updated`, `outdated` or `unknown`, as [Who is updated](#who-is-updated) tells.
- `failed` is `true` for an outdated node that the system of the last update failed to reach, or to switch.
- `activity` is `building`, `sending`, `receiving` or `switching`, and `null` when the node is not in an update.
- `peers` are the nodes it is connected to, and `null` when that is unknown.

Later versions may add keys, but not change these. The connection ends when the program closes its side of it, or when ranka stops, as it may in the middle of an update; the program then connects again.

The socket takes no orders, so reading the state never gives the power to update the fleet. A program that wants a button for that runs `pkexec ranka update` (`/run/wrappers/bin/pkexec` when its `PATH` is not that of a session): polkit asks for an administrator's password in a window of its own, which takes `security.polkit.enable`, `security.polkit.enablePkexecWrapper` (from NixOS 26.11 on) and a polkit agent in the session. The program never sees the password.

## NixOS module

The flake exposes `nixosModules.ranka` (also the default). The user declares the fleet once, in a module every host imports, and each host picks its own node by its host name:

```nix
services.ranka = {
  enable = true;
  keyFile = config.sops.secrets.ranka.path;
  openFirewall = true;             # default false
  flake = "github:machado/fleet";  # needed by the builder
  updateSchedule = "daily";        # default; null for never
  nodes = {
    ada = {
      address = "ada.example.org:7265";
      publicKey = "…";             # what ranka keygen printed
      roles = [ "builder" ];       # default none; also "depot"
    };
    machado = {
      address = "machado.example.org:7265";
      publicKey = "…";
    };
  };
};
```

`node`, `listen`, `heartbeatInterval`, `pushLock`, `repository`, `stateDir`, `socket`, `statusSocket`, `statusGroup` and `package` have defaults. A host the fleet does not declare, a second builder, a builder without `flake`, a malformed public key, a `statusGroup` that does not exist or a key file in the Nix store fails the evaluation.

The module writes `/etc/ranka/ranka.toml` and runs `ranka node` as the systemd service `ranka`, as root, which restarts when the fleet changes. With the default `stateDir`, systemd creates it as the service's `StateDirectory`, readable by root alone. Git runs with no terminal prompt and with SSH in batch mode, so a missing password or an unknown host key fails the fetch at once instead of holding it up. The file is in the Nix store, which anyone on the machine can read, so it never holds the private key, only a path. systemd hands the key over as a credential, so its file may stay readable by root alone.

The builder also gets a systemd timer, `ranka-update`, which runs `ranka update` at the times `updateSchedule` gives, every day by default. The other nodes have none, so the fleet gets a single update each time. A time missed while the builder was off is made up for when it boots.

With `systemd.enable = false` the module creates no service and no timer: it only installs ranka and writes the file, which then points straight at `keyFile`, and the user runs `ranka node` as root with any other supervisor. ranka itself does not depend on systemd to run, only to switch, as NixOS does: it stays in the foreground, logs to stderr and stops on SIGTERM.

## Network

`internal/domain/fleet` states what ranka needs from the network as the `Network` contract: run, send a message or open a stream to a node, and tell a `Listener` when a node joins, sends a message, opens a stream or leaves. What concerns one node is told in order. `internal/infra/network` fulfills it with one TCP connection kept open between every two nodes.

- **Who dials:** of two nodes, the one with the lowest id, so they never open two connections to each other. It must be able to reach the other's address. It tries again after 100 ms, then twice as long each time, up to 30 s.
- **Security:** TLS 1.3 on both sides. Each node presents a certificate made from its key, and accepts only the keys the fleet declares; certificate authorities, names and dates play no part. The protocol's version (`ranka/1`) is negotiated in the handshake, so nodes that could not understand each other don't connect.
- **Heartbeats:** each side sends one every interval. A connection silent for three intervals is closed, and its node has left; this is how a node that lost power is noticed.
- **Replacement:** a new connection from a node closes the previous one, which a node that restarted may have left open on the other side.
- **Messages:** up to 1 MiB each. Sending does not confirm that the message arrived.
- **Streams:** for anything bigger, a node opens a stream to another one: a connection of its own, on the same port and with the same keys, so it never delays the heartbeats. It is always dialed by the node that dials the other, at the other's request if need be, so the builder also reaches a node whose address it can't.

## Packaging and releases

The flake exposes the `ranka` package (also the default), a static binary (`CGO_ENABLED=0`), and three shells: `default` for development, `ci` with only Go and `lint` with what the lint needs. Every pull request builds the package on `x86_64-linux` and `aarch64-linux`, checks the formatting of the Go and Nix files and runs `go vet` and golangci-lint (`.github/scripts/lint.sh`), runs the tests with at least 90% coverage, and boots virtual machines through the NixOS module (Linux only): `checks.<system>.nixos-module` runs three nodes that join and leave, and asks for their status and connections, and `checks.<system>.update` updates two from end to end, one order coming through polkit, publishes a change without touching the lock, and leaves one behind. The publication also finds a stale lock in the state directory, which it must ignore. Merging a `release/vX.Y.Z` or `hotfix/vX.Y.Z` branch into `main` tags the version and publishes the binaries as a GitHub release.

## Design

None of this is built yet. When a part is built, its text moves to a section above that describes the code.

### Fleet

The [NixOS module](#nixos-module) also takes each node's score.

### Roles

The builder is built, and a node without a role is a peasant. The king is not, so any node can start an update for now. A node has one or more of three roles, declared as capabilities, so one machine can be king and builder at once:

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

### Orders and rounds in an update

The [update](#update) will start with a king that takes the stick and gets the round's number. The builder will send each node the king's signed order along with its system, and the node will check the order and the round before it switches.

ranka uses only Nix itself: no Colmena, no binary cache, no CI server, webhook or polling, and no scheduler of its own: the module leaves that to a systemd timer. The fleet's flake keeps ordinary `nixosConfigurations`, so `nixos-rebuild --target-host` still updates a host by hand when ranka cannot.

### Catching up

[Depots](#depots) already send a node that comes back the system of the last update, without rounds or signed orders. The rest of this section is not built yet.

A node that was off during a round comes back behind. When it reconnects, it compares the highest round its neighbours have seen with the last round it applied. If it is behind, it asks any node for the signed order of the latest round, and applies only that one when it missed several; the system comes from the builder or from any node that already has the path in its store. Since the order is signed by a king, it does not matter who delivers it. Catching up is not a new round, so it needs no talking stick.

### Security

Telling a node to switch systems amounts to root on it, so every node has a key pair, always. Every order is signed by a king, and a node acts on it only when the signature belongs to a king declared in the fleet. The builder signs what it builds with `nix store sign`, and every node lists the builders' keys in `trusted-public-keys`, so it accepts only systems a builder of the fleet made. Secrets go through sops-nix and are decrypted only on the node that uses them.

Nodes already receive systems as untrusted clients of their store, so they accept only what a builder signed ([Signatures](#signatures)). What is left is for a node to switch only to a system that an order signed by a king names.
