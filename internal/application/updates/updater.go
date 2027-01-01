package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"

	"charm.land/log/v2"

	"ranka/internal/application/systems"
	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

// ErrBusy tells that the builder is still working on a previous update.
var ErrBusy = errors.New("an update is already running")

// Progress learns how an update goes on this node.
type Progress interface {
	// Begin is told of an activity until end is called.
	Begin(activity fleet.Activity) (end func())
	// Built is told of the systems the builder is about to send.
	Built(systems fleet.Systems)
	// Switched is told how a switch of this machine ended.
	Switched(system nix.StorePath, err error)
}

// Updater is a node's part in the fleet's updates: it passes orders on to the
// builder, updates the fleet when it is the builder, and switches this machine
// to the systems the builder sends.
type Updater struct {
	self     fleet.Node
	members  fleet.Fleet
	lockFile string
	// signingKey is the file with the key the builder signs systems with.
	signingKey string
	source     nix.FlakeRepository
	pushLock   bool
	network    fleet.Network
	flakes     nix.FlakeService
	store      nix.StoreService
	system     nix.SystemService
	progress   Progress

	updating atomic.Bool
	orders   chan kind
	received chan nix.StorePath
}

// New takes the file that keeps the flake's updated lock, the file with the key
// to sign systems with, the flake's repository and whether to push the lock
// there, all of which only the builder uses.
func New(self fleet.Node, members fleet.Fleet, lockFile, signingKey string, source nix.FlakeRepository, pushLock bool, network fleet.Network, flakes nix.FlakeService, store nix.StoreService, system nix.SystemService, progress Progress) *Updater {
	return &Updater{
		self:       self,
		members:    members,
		lockFile:   lockFile,
		signingKey: signingKey,
		source:     source,
		pushLock:   pushLock,
		network:    network,
		flakes:     flakes,
		store:      store,
		system:     system,
		progress:   progress,
		orders:     make(chan kind, 1),
		received:   make(chan nix.StorePath, 1),
	}
}

// Run carries out the orders this node accepted until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case order := <-u.orders:
			if err := u.carryOut(ctx, order); err != nil {
				log.Error("The order failed", "order", order, "err", err)
			}
			u.updating.Store(false)
		case system := <-u.received:
			u.activate(ctx, system)
		}
	}
}

func (u *Updater) carryOut(ctx context.Context, order kind) error {
	defer u.progress.Begin(fleet.Building)()
	flake, err := u.source.Fetch(ctx)
	if err != nil {
		return fmt.Errorf("failed to fetch the flake's repository: %w", err)
	}
	log.Info("Fetched the flake", "order", order, "flake", flake)
	build := u.buildUpdated
	if order == kindPublish {
		build = u.buildCommitted
	}
	built, err := build(ctx, flake)
	if err != nil {
		return err
	}
	if err := u.sign(ctx, built); err != nil {
		return err
	}
	paths := fleet.Systems{}
	for _, system := range built {
		paths[system.Host] = system.Path
	}
	u.progress.Built(paths)
	u.keepAll(paths)
	u.distribute(ctx, paths)
	return nil
}

// buildUpdated keeps and pushes the lock only once every system is built, so one
// that breaks a build reaches neither a publication nor the repository. Failing
// to push does not hold the fleet back.
func (u *Updater) buildUpdated(ctx context.Context, flake nix.Flake) ([]systems.System, error) {
	updated := u.lockFile + ".new"
	if err := u.flakes.UpdateLock(ctx, flake, updated); err != nil {
		return nil, fmt.Errorf("failed to update the lock: %w", err)
	}
	built, err := systems.Build(ctx, u.flakes, flake, updated)
	if err != nil {
		return nil, err
	}
	if err := u.source.KeepLock(updated, u.lockFile); err != nil {
		return nil, fmt.Errorf("failed to keep the updated lock: %w", err)
	}
	if !u.pushLock {
		return built, nil
	}
	if err := u.source.PushLock(ctx, u.lockFile); err != nil {
		log.Error("Failed to push the lock to the flake's repository", "err", err)
	} else {
		log.Info("The flake's repository has the updated lock")
	}
	return built, nil
}

// buildCommitted takes the lock of the last update while the repository lacks
// it, as when it is not pushed, so a publication does not take the fleet back
// to older inputs. Once the flake changes, the repository's lock is the one
// that matches it.
func (u *Updater) buildCommitted(ctx context.Context, flake nix.Flake) ([]systems.System, error) {
	lockFile, err := u.source.KeptLock(u.lockFile)
	if errors.Is(err, nix.ErrStaleLock) {
		log.Warn("Ignored the lock of the last update, since flake.nix or flake.lock may have changed in the repository, and used the repository's", "ignored", u.lockFile)
	} else if err != nil {
		return nil, fmt.Errorf("failed to read the lock of the last update: %w", err)
	}
	return systems.Build(ctx, u.flakes, flake, lockFile)
}

// sign signs every system and all it depends on, since the nodes take nothing
// else, and fails before any is sent if one can't be signed.
func (u *Updater) sign(ctx context.Context, built []systems.System) error {
	for _, system := range built {
		if err := u.store.Sign(ctx, system.Path, u.signingKey); err != nil {
			return fmt.Errorf("failed to sign the system of %s: %w", system.Host, err)
		}
	}
	return nil
}

// keepAll keeps every system on the builder, which may have to send them
// again to a node that catches up.
func (u *Updater) keepAll(paths fleet.Systems) {
	for host, path := range paths {
		if err := u.store.Keep(host, path); err != nil {
			log.Error("Failed to keep a system, which may be collected as garbage", "host", host, "err", err)
		}
	}
}

// distribute leaves this machine for last, since switching may restart ranka
// and would cut the other nodes off.
func (u *Updater) distribute(ctx context.Context, paths fleet.Systems) {
	defer u.progress.Begin(fleet.Sending)()
	var deliveries sync.WaitGroup
	for _, node := range u.members {
		path, found := paths[node.Name]
		switch {
		case !found:
			log.Warn("The flake has no system for a node", "node", node.Name)
		case node.Id() != u.self.Id():
			deliveries.Go(func() {
				if slices.Contains(node.Roles, fleet.Depot) {
					u.stock(ctx, node, paths)
				}
				if err := u.deliver(ctx, node, path); err != nil {
					log.Error("Failed to send a node its system", "node", node.Name, "err", err)
				}
			})
		}
	}
	deliveries.Wait()
	if own, found := paths[u.self.Name]; found {
		u.activate(ctx, own)
	}
}

// stock sends a depot the systems of the other nodes, to keep.
func (u *Updater) stock(ctx context.Context, depot fleet.Node, paths fleet.Systems) {
	open := func(ctx context.Context) (io.ReadWriteCloser, error) { return u.network.Open(ctx, depot.Id()) }
	for host, path := range paths {
		if host == depot.Name {
			continue
		}
		err := u.store.Send(ctx, path, open)
		if err == nil {
			err = u.network.Send(depot.Id(), message{Kind: kindKeep, System: path, Host: host}.encode())
		}
		if err != nil {
			log.Error("Failed to send a depot the system of another node", "depot", depot.Name, "host", host, "err", err)
		}
	}
}

func (u *Updater) deliver(ctx context.Context, node fleet.Node, system nix.StorePath) error {
	log.Info("Sending the system...", "node", node.Name)
	open := func(ctx context.Context) (io.ReadWriteCloser, error) { return u.network.Open(ctx, node.Id()) }
	if err := u.store.Send(ctx, system, open); err != nil {
		// The node tells the fleet, since it can't tell a refused path from
		// one that never came.
		return errors.Join(err, u.network.Send(node.Id(), message{Kind: kindUndelivered, System: system}.encode()))
	}
	if err := u.network.Send(node.Id(), message{Kind: kindActivate, System: system}.encode()); err != nil {
		return err
	}
	log.Info("Sent the system", "node", node.Name)
	return nil
}

func (u *Updater) activate(ctx context.Context, system nix.StorePath) {
	defer u.progress.Begin(fleet.Switching)()
	log.Info("Switching to the system...", "system", system)
	err := u.system.Activate(ctx, system)
	if ctx.Err() != nil {
		log.Info("Stopping before the switch ends, which goes on without ranka", "system", system)
		return
	}
	u.progress.Switched(system, err)
	if err != nil {
		log.Error("Failed to switch to the system", "system", system, "err", err)
		return
	}
	log.Info("Switched to the system", "system", system)
}

// Update updates the flake's lock and then the whole fleet, or asks the
// builder to. It returns before the update is done.
func (u *Updater) Update() error {
	return u.order(kindUpdate)
}

func (u *Updater) order(order kind) error {
	builder, found := u.members.Builder()
	if !found {
		return errors.New("the fleet declares no builder")
	}
	if builder.Id() == u.self.Id() {
		return u.accept(order)
	}
	if err := u.network.Send(builder.Id(), message{Kind: order}.encode()); err != nil {
		return fmt.Errorf("failed to reach the builder, %s: %w", builder.Name, err)
	}
	log.Info("Passed the order on to the builder", "order", order, "builder", builder.Name)
	return nil
}

func (u *Updater) accept(order kind) error {
	if !u.updating.CompareAndSwap(false, true) {
		return ErrBusy
	}
	u.orders <- order
	return nil
}

// Publish sends the whole fleet the flake as it is in its repository, lock
// included, or asks the builder to. It returns before that is done.
func (u *Updater) Publish() error {
	return u.order(kindPublish)
}

// Receive acts on a message another node sent, without waiting for the work
// it starts.
func (u *Updater) Receive(from fleet.Node, content []byte) {
	if err := u.receive(from, content); err != nil {
		log.Warn("Ignored a message", "node", from.Name, "err", err)
	}
}

func (u *Updater) receive(from fleet.Node, content []byte) error {
	received, err := parseMessage(content)
	if err != nil {
		return err
	}
	builder, _ := u.members.Builder()
	switch received.Kind {
	case kindUpdate, kindPublish:
		if builder.Id() != u.self.Id() {
			return errors.New("this node is not the builder")
		}
		return u.accept(received.Kind)
	case kindKeep:
		if builder.Id() != from.Id() || !slices.Contains(u.self.Roles, fleet.Depot) {
			return errors.New("only a depot keeps systems, and only from the builder")
		}
		return u.store.Keep(received.Host, received.System)
	}
	if !u.members.Supplies(from.Id()) {
		return errors.New("only the builder and the depots send systems")
	}
	if received.Kind == kindUndelivered {
		log.Error("A system could not be added to this machine's store, so it stays as it is; a path without a valid signature by a builder is refused", "node", from.Name, "system", received.System)
		u.progress.Switched(received.System, errors.New("the system could not be delivered"))
		return nil
	}
	// Only the latest system matters, so it replaces one still waiting.
	select {
	case <-u.received:
	default:
	}
	u.received <- received.System
	return nil
}

// Serve lets the builder and the depots add systems to this machine's store.
func (u *Updater) Serve(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser) {
	if !u.members.Supplies(from.Id()) {
		log.Warn("Refused a stream, since only the builder and the depots send systems", "node", from.Name)
		return
	}
	defer u.progress.Begin(fleet.Receiving)()
	if err := u.store.Receive(ctx, stream); err != nil {
		log.Error("Failed to receive from the builder", "err", err)
	}
}
