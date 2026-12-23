# Source layout

`internal/` holds exactly three directories, one per DDD layer, as in lum. Never create another directory directly under it: every package goes under one of the three. Dependencies point inwards: `infra` and `application` import `domain`, and `domain` imports neither. `cmd/ranka` wires them.

- `domain/`: value objects, rules and the contracts the domain depends on. `domain/nix` holds `Flake`, `Host` and `StorePath`, which are only made from outside input through their `Parse` functions, `Repository`, and the contracts `LockRepository`, `FlakeService`, `StoreService` and `SystemService`. `domain/fleet` holds `Node`, `NodeId`, `Role`, `Fleet`, `Status` and `Systems`, and the `Network`, `Listener` and `SystemsRepository` contracts.
- `application/`: use cases, which take the contracts they need as parameters. `application/systems` has `Build`, `application/nodes` has `Presence`, which keeps the node in touch with the fleet and knows who is connected and who is updated, through the reports nodes send each other, and `application/updates` has `Updater`, a node's part in an update, along with the messages nodes exchange.
- `infra/`: concrete implementations, and everything that talks to the outside world. `infra/nix` has `Service`, which fulfills the three Nix contracts; `infra/network` keeps the connections between nodes; `infra/git` pushes the lock to the flake's repository; `infra/control` is the Unix socket through which `ranka update`, `ranka status` and `ranka nodes` reach the machine's node; `infra/config` reads the TOML file; `infra/state` keeps on disk the systems of the last update; `infra/keys` creates and reads private keys.

Only `infra/nix` runs Nix. Everything else goes through the contracts of `domain/nix`; when ranka needs something new from Nix, add it to a contract and to `Service`. Name the operation after what the domain wants (`BuildSystem`), never after a Nix command or flag.

`Service` runs programs through a `Command` function, so its tests pass a fake and check the command lines. `NewCommand` gives the real one, tested with `sh`, never with `nix`.

Nothing outside `infra/network` may depend on how the nodes keep in touch, since a ping may one day replace the connections: go through `fleet.Network`. A `Listener` must return quickly, because it holds up everything else that comes from the same node. The network's tests use the loopback, with short heartbeats. Change `protocol` in `tls.go` when nodes of two versions could no longer understand each other.
