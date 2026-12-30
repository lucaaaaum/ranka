package nodes

import (
	"bytes"
	"context"
	"io"
	"maps"
	"slices"
	"sync"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

// checkInterval is how often a node looks for a system that someone switched
// to without ranka.
const checkInterval = 10 * time.Second

// Presence keeps a node in touch with the rest of the fleet, and knows how
// every node is doing.
type Presence struct {
	self       fleet.Node
	nodes      map[fleet.NodeId]fleet.Node
	system     nix.SystemService
	repository fleet.SystemsRepository
	started    time.Time
	changed    chan struct{}

	mutex      sync.Mutex
	others     []*other
	latest     fleet.Systems
	activities []*fleet.Activity
	failed     nix.StorePath
	// watched is closed, and replaced, when the status changes.
	watched chan struct{}
}

// other is what this node knows of another one.
type other struct {
	node      fleet.Node
	connected bool
	since     time.Time
	report    report
}

func NewPresence(self fleet.Node, members fleet.Fleet, system nix.SystemService, repository fleet.SystemsRepository) *Presence {
	p := &Presence{
		self:       self,
		nodes:      map[fleet.NodeId]fleet.Node{},
		system:     system,
		repository: repository,
		started:    time.Now(),
		changed:    make(chan struct{}, 1),
		watched:    make(chan struct{}),
	}
	for _, node := range members.Except(self.Id()) {
		p.nodes[node.Id()] = node
		p.others = append(p.others, &other{node: node, since: p.started})
	}
	if keeps(self) {
		latest, err := repository.Load()
		if err != nil {
			log.Warn("Failed to read the systems of the last update, so nobody knows which nodes are updated until the next one", "err", err)
		}
		p.latest = latest
	}
	return p
}

// Run keeps the node in touch until ctx ends, and hands receive the messages
// of the other nodes, and serve the streams they open. receive must return
// quickly, while serve may last as long as a stream.
func (p *Presence) Run(ctx context.Context, network fleet.Network, receive func(from fleet.Node, message []byte), serve func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)) error {
	var reporting sync.WaitGroup
	defer reporting.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reporting.Go(func() { p.keepReporting(ctx, network) })
	return network.Run(ctx, listener{Presence: p, receive: receive, serve: serve})
}

func (p *Presence) keepReporting(ctx context.Context, network fleet.Network) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.changed:
			last = nil
		case <-ticker.C:
		}
		current := p.ownReport().encode()
		if bytes.Equal(current, last) {
			continue
		}
		last = current
		p.tellWatchers()
		for id := range p.nodes {
			// A node out of reach gets the report when it joins.
			if err := network.Send(id, current); err != nil {
				log.Debug("Failed to report to a node", "node", p.nodes[id].Name, "err", err)
			}
		}
	}
}

func (p *Presence) ownReport() report {
	system, err := p.system.Current()
	if err != nil {
		log.Debug("Failed to tell which system this machine runs", "err", err)
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	own := report{System: system, Failed: p.failed, Connected: []fleet.NodeId{}}
	for _, other := range p.others {
		if other.connected {
			own.Connected = append(own.Connected, other.node.Id())
		}
	}
	if len(p.activities) > 0 {
		own.Activity = *p.activities[len(p.activities)-1]
	}
	if keeps(p.self) {
		own.Latest = p.latest
	}
	return own
}

// keeps tells whether the node knows the systems of the last update on its
// own: the builder, which built them, and every depot, which keeps them.
func keeps(node fleet.Node) bool {
	return slices.Contains(node.Roles, fleet.Builder) || slices.Contains(node.Roles, fleet.Depot)
}

func (p *Presence) tellWatchers() {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	close(p.watched)
	p.watched = make(chan struct{})
}

// Begin tells the fleet what this node is doing until end is called. When
// activities overlap, the last to begin is the one told.
func (p *Presence) Begin(activity fleet.Activity) (end func()) {
	begun := &activity
	p.mutex.Lock()
	p.activities = append(p.activities, begun)
	p.mutex.Unlock()
	p.signal()
	return func() {
		p.mutex.Lock()
		p.activities = slices.DeleteFunc(p.activities, func(other *fleet.Activity) bool { return other == begun })
		p.mutex.Unlock()
		p.signal()
	}
}

func (p *Presence) signal() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// Built tells the fleet which systems an update built, so every node knows
// who is still to switch.
func (p *Presence) Built(systems fleet.Systems) {
	if err := p.repository.Save(systems); err != nil {
		log.Error("Failed to save the systems of the update, so a restart forgets which nodes are updated", "err", err)
	}
	p.mutex.Lock()
	p.latest = systems
	p.mutex.Unlock()
	p.signal()
}

// Switched tells the fleet when this machine failed to switch to a system, so
// the others can tell it from one that was left behind.
func (p *Presence) Switched(system nix.StorePath, err error) {
	p.mutex.Lock()
	p.failed = ""
	if err != nil {
		p.failed = system
	}
	p.mutex.Unlock()
	p.signal()
}

// Latest gives the systems of the last update, as far as this node knows.
func (p *Presence) Latest() fleet.Systems {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return maps.Clone(p.latest)
}

// Watch gives the status and a channel that is closed once it changes, while
// Run is running.
func (p *Presence) Watch() (fleet.Status, <-chan struct{}) {
	p.mutex.Lock()
	watched := p.watched
	p.mutex.Unlock()
	return p.Status(), watched
}

// Status can be asked at any time, even while Run is not running.
func (p *Presence) Status() fleet.Status {
	own := p.ownReport()
	p.mutex.Lock()
	defer p.mutex.Unlock()
	status := fleet.Status{{
		Node:      p.self,
		Connected: true,
		Since:     p.started,
		Update:    p.latest.StateOf(p.self.Name, own.System, own.Failed),
		Activity:  own.Activity,
		Peers:     p.namesOf(own.Connected),
	}}
	for _, other := range p.others {
		status = append(status, fleet.NodeStatus{
			Node:      other.node,
			Connected: other.connected,
			Since:     other.since,
			Update:    p.latest.StateOf(other.node.Name, other.report.System, other.report.Failed),
			Activity:  other.report.Activity,
			Peers:     p.namesOf(other.report.Connected),
		})
	}
	return status
}

// namesOf leaves out the nodes that this one does not have in its fleet, and
// keeps nil as it is.
func (p *Presence) namesOf(ids []fleet.NodeId) []nix.Host {
	if ids == nil {
		return nil
	}
	names := []nix.Host{}
	for _, id := range ids {
		if node, found := p.nodes[id]; found {
			names = append(names, node.Name)
		} else if id == p.self.Id() {
			names = append(names, p.self.Name)
		}
	}
	return names
}

// listener records and logs what happens to the other nodes.
type listener struct {
	*Presence
	receive func(from fleet.Node, message []byte)
	serve   func(ctx context.Context, from fleet.Node, stream io.ReadWriteCloser)
}

func (l listener) Joined(node fleet.NodeId) {
	l.change(node, func(other *other) { other.connected, other.since = true, time.Now() })
	l.signal()
	log.Info("A node joined", "node", l.nodes[node].Name)
}

func (p *Presence) change(node fleet.NodeId, change func(*other)) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	for _, other := range p.others {
		if other.node.Id() == node {
			change(other)
		}
	}
}

func (l listener) Received(from fleet.NodeId, message []byte) {
	received, isReport, err := parseReport(message)
	switch {
	case !isReport:
		l.receive(l.nodes[from], message)
	case err != nil:
		log.Warn("Ignored a report", "node", l.nodes[from].Name, "err", err)
	default:
		var learned fleet.Systems
		l.change(from, func(other *other) {
			other.report = received
			if l.learnsFrom(other.node, received) {
				if !maps.Equal(l.latest, received.Latest) {
					learned = received.Latest
				}
				l.latest = received.Latest
			}
		})
		if learned != nil && slices.Contains(l.self.Roles, fleet.Depot) {
			if err := l.repository.Save(learned); err != nil {
				log.Error("Failed to save the systems of the last update, so a restart forgets them", "err", err)
			}
		}
		l.tellWatchers()
	}
}

// learnsFrom takes the systems of the last update from the builder, or from a
// depot while the builder is away, since the depot learned them from it.
// The mutex must be held.
func (p *Presence) learnsFrom(node fleet.Node, received report) bool {
	if slices.Contains(node.Roles, fleet.Builder) {
		return true
	}
	if !slices.Contains(node.Roles, fleet.Depot) || received.Latest == nil || slices.Contains(p.self.Roles, fleet.Builder) {
		return false
	}
	for _, other := range p.others {
		if slices.Contains(other.node.Roles, fleet.Builder) && other.connected {
			return false
		}
	}
	return true
}

func (l listener) Left(node fleet.NodeId) {
	l.change(node, func(other *other) {
		other.connected, other.since = false, time.Now()
		other.report.Connected = nil
		// Nobody knows how what it was doing ended.
		if other.report.Activity != fleet.Idle {
			other.report = report{}
		}
	})
	l.signal()
	log.Warn("A node left", "node", l.nodes[node].Name)
}

func (l listener) Opened(ctx context.Context, from fleet.NodeId, stream io.ReadWriteCloser) {
	l.serve(ctx, l.nodes[from], stream)
}
