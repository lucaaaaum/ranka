package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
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
}

// Updater is a node's part in the fleet's updates: it passes orders on to the
// builder, updates the fleet when it is the builder, and switches this machine
// to the systems the builder sends.
type Updater struct {
	self     fleet.Node
	members  fleet.Fleet
	flake    nix.Flake
	lockFile string
	locks    nix.LockRepository
	network  fleet.Network
	flakes   nix.FlakeService
	store    nix.StoreService
	system   nix.SystemService
	progress Progress

	updating atomic.Bool
	orders   chan struct{}
	received chan nix.StorePath
}

// New takes the flake the fleet is built from and the file that keeps its
// updated lock, both of which only the builder uses, and the repository that
// receives the lock, or nil to keep it only on this machine.
func New(self fleet.Node, members fleet.Fleet, flake nix.Flake, lockFile string, locks nix.LockRepository, network fleet.Network, flakes nix.FlakeService, store nix.StoreService, system nix.SystemService, progress Progress) *Updater {
	return &Updater{
		self:     self,
		members:  members,
		flake:    flake,
		lockFile: lockFile,
		locks:    locks,
		network:  network,
		flakes:   flakes,
		store:    store,
		system:   system,
		progress: progress,
		orders:   make(chan struct{}, 1),
		received: make(chan nix.StorePath, 1),
	}
}

// Run carries out the orders this node accepted until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-u.orders:
			if err := u.update(ctx); err != nil {
				log.Error("The update failed", "err", err)
			}
			u.updating.Store(false)
		case system := <-u.received:
			u.activate(ctx, system)
		}
	}
}

func (u *Updater) update(ctx context.Context) error {
	defer u.progress.Begin(fleet.Building)()
	log.Info("Updating the fleet...", "flake", u.flake)
	publish := u.prepareToPublish(ctx)
	if err := u.flakes.UpdateLock(ctx, u.flake, u.lockFile); err != nil {
		return fmt.Errorf("failed to update the lock: %w", err)
	}
	built, err := systems.Build(ctx, u.flakes, u.flake, u.lockFile)
	if err != nil {
		return err
	}
	publish()
	paths := fleet.Systems{}
	for _, system := range built {
		paths[system.Host] = system.Path
	}
	u.progress.Built(paths)
	u.distribute(ctx, paths)
	return nil
}

// prepareToPublish gives what publishes the lock once every system is built,
// so one that breaks a build never reaches the repository. Failing to publish
// does not hold the fleet back.
func (u *Updater) prepareToPublish(ctx context.Context) func() {
	if u.locks == nil {
		return func() {}
	}
	if err := u.locks.Prepare(ctx); err != nil {
		log.Error("Failed to get the flake's repository, so its lock will not be updated", "err", err)
		return func() {}
	}
	return func() {
		if err := u.locks.Publish(ctx, u.lockFile); err != nil {
			log.Error("Failed to push the lock to the flake's repository", "err", err)
			return
		}
		log.Info("The flake's repository has the updated lock")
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

func (u *Updater) deliver(ctx context.Context, node fleet.Node, system nix.StorePath) error {
	log.Info("Sending the system...", "node", node.Name)
	open := func(ctx context.Context) (io.ReadWriteCloser, error) { return u.network.Open(ctx, node.Id()) }
	if err := u.store.Send(ctx, system, open); err != nil {
		return err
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
	if err != nil {
		log.Error("Failed to switch to the system", "system", system, "err", err)
		return
	}
	log.Info("Switched to the system", "system", system)
}

// Order starts an update of the whole fleet, or asks the builder to. It
// returns before the update is done.
func (u *Updater) Order() error {
	builder, found := u.members.Builder()
	if !found {
		return errors.New("the fleet declares no builder")
	}
	if builder.Id() == u.self.Id() {
		return u.accept()
	}
	if err := u.network.Send(builder.Id(), message{Kind: kindUpdate}.encode()); err != nil {
		return fmt.Errorf("failed to reach the builder, %s: %w", builder.Name, err)
	}
	log.Info("Asked the builder for an update", "builder", builder.Name)
	return nil
}

func (u *Updater) accept() error {
	if !u.updating.CompareAndSwap(false, true) {
		return ErrBusy
	}
	u.orders <- struct{}{}
	return nil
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
	if received.Kind == kindUpdate {
		if builder.Id() != u.self.Id() {
			return errors.New("this node is not the builder")
		}
		return u.accept()
	}
	if builder.Id() != from.Id() {
		return errors.New("only the builder sends systems")
	}
	// Only the latest system matters, so it replaces one still waiting.
	select {
	case <-u.received:
	default:
	}
	u.received <- received.System
	return nil
}

// Serve lets the builder add systems to this machine's store.
func (u *Updater) Serve(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser) {
	if builder, _ := u.members.Builder(); builder.Id() != from.Id() {
		log.Warn("Refused a stream, since only the builder sends systems", "node", from.Name)
		return
	}
	defer u.progress.Begin(fleet.Receiving)()
	if err := u.store.Receive(ctx, stream); err != nil {
		log.Error("Failed to receive from the builder", "err", err)
	}
}
