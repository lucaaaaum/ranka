package nodes

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/log/v2"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

const (
	oldSystem = nix.StorePath("/nix/store/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-nixos-system")
	newSystem = nix.StorePath("/nix/store/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-nixos-system")
)

var (
	ada     = fleet.Node{Name: "ada", PublicKey: ed25519.PublicKey("a"), Roles: []fleet.Role{fleet.Builder}}
	machado = fleet.Node{Name: "machado", PublicKey: ed25519.PublicKey("m")}
	grace   = fleet.Node{Name: "grace", PublicKey: ed25519.PublicKey("g")}
	members = fleet.Fleet{ada, machado, grace}
)

// machine stands for the network, Nix and the disk of a node.
type machine struct {
	fleet.Network
	nix.SystemService
	run    func(ctx context.Context, listener fleet.Listener)
	saved  fleet.Systems
	broken bool

	mutex  sync.Mutex
	system nix.StorePath
	sent   []string
}

func (m *machine) Run(ctx context.Context, listener fleet.Listener) error {
	m.run(ctx, listener)
	return nil
}

func (m *machine) Send(to fleet.NodeId, message []byte) error {
	if to == grace.Id() {
		return fleet.ErrUnreachable
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.sent = append(m.sent, string(message))
	return nil
}

func (m *machine) Current() (nix.StorePath, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.system == "" {
		return "", errors.New("not NixOS")
	}
	return m.system, nil
}

func (m *machine) switchTo(system nix.StorePath) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.system = system
}

func (m *machine) takeSent() []string {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	sent := m.sent
	m.sent = nil
	return sent
}

func (m *machine) Load() (fleet.Systems, error) { return m.saved, m.failure() }

func (m *machine) failure() error {
	if m.broken {
		return errors.New("broken disk")
	}
	return nil
}

func (m *machine) Save(systems fleet.Systems) error {
	m.saved = systems
	return m.failure()
}

func run(t *testing.T, presence *Presence, m *machine, during func(ctx context.Context, listener fleet.Listener)) {
	t.Helper()
	m.run = during
	unexpected := func(from fleet.Node, message []byte) { t.Errorf("%s sent %q", from.Name, message) }
	if err := presence.Run(t.Context(), m, unexpected, nil); err != nil {
		t.Error(err)
	}
}

func expect(t *testing.T, presence *Presence, moment string, want ...fleet.NodeStatus) {
	t.Helper()
	got := presence.Status()
	for i := range got {
		got[i].Since = time.Time{}
	}
	same := func(a, b fleet.NodeStatus) bool {
		return a.Node.Name == b.Node.Name && a.Connected == b.Connected && a.Update == b.Update && a.Activity == b.Activity && (a.Peers == nil) == (b.Peers == nil) && slices.Equal(a.Peers, b.Peers)
	}
	if !slices.EqualFunc(got, want, same) {
		t.Errorf("%s, Status = %+v, want %+v", moment, got, want)
	}
}

func TestPresenceHandsOnWhatIsNotAReport(t *testing.T) {
	var logs strings.Builder
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	var received []string
	opened := ""
	m := &machine{run: func(ctx context.Context, listener fleet.Listener) {
		listener.Joined(ada.Id())
		for _, message := range []string{"hello", `{"kind":"update"}`, `{"kind":"report","activity":"conquering"}`, `{"kind":"report","system":"/tmp"}`, `{"kind":"report","system":1}`} {
			listener.Received(ada.Id(), []byte(message))
		}
		listener.Opened(ctx, ada.Id(), nil)
		listener.Left(ada.Id())
	}}

	receive := func(from fleet.Node, message []byte) {
		received = append(received, string(from.Name)+": "+string(message))
	}
	serve := func(_ context.Context, from fleet.Node, _ io.ReadWriteCloser) { opened = string(from.Name) }
	if err := NewPresence(machado, members, m, m).Run(t.Context(), m, receive, serve); err != nil {
		t.Fatal(err)
	}

	if want := []string{"ada: hello", `ada: {"kind":"update"}`}; !slices.Equal(received, want) || opened != "ada" {
		t.Errorf("received %q, want %q, and a stream from %q", received, want, opened)
	}
	if got := strings.Count(logs.String(), "node=ada"); got != 5 {
		t.Errorf("logged ada %d times, want it joining, leaving and sending three bad reports:\n%s", got, logs.String())
	}
}

func TestStatusFollowsTheOtherNodes(t *testing.T) {
	m := &machine{system: oldSystem}
	presence := NewPresence(machado, members, m, m)
	run(t, presence, m, func(_ context.Context, listener fleet.Listener) {
		self := fleet.NodeStatus{Node: machado, Connected: true, Update: fleet.Unknown, Peers: []nix.Host{}}
		away := fleet.NodeStatus{Node: grace, Update: fleet.Unknown}
		expect(t, presence, "at the start", self, fleet.NodeStatus{Node: ada, Update: fleet.Unknown}, away)

		listener.Joined(ada.Id())
		listener.Received(ada.Id(), report{System: oldSystem, Activity: fleet.Sending, Connected: []fleet.NodeId{machado.Id(), grace.Id(), "stranger"}, Latest: fleet.Systems{"ada": newSystem, "machado": oldSystem, "grace": newSystem}}.encode())
		self.Update, self.Peers = fleet.Updated, []nix.Host{"ada"}
		builder := fleet.NodeStatus{Node: ada, Connected: true, Update: fleet.Outdated, Activity: fleet.Sending, Peers: []nix.Host{"machado", "grace"}}
		expect(t, presence, "while the builder sends", self, builder, away)

		listener.Joined(grace.Id())
		listener.Received(grace.Id(), report{System: oldSystem, Latest: fleet.Systems{"machado": newSystem}}.encode())
		self.Peers = []nix.Host{"ada", "grace"}
		away = fleet.NodeStatus{Node: grace, Connected: true, Update: fleet.Outdated}
		expect(t, presence, "with the report of a node that is not the builder", self, builder, away)

		listener.Left(ada.Id())
		listener.Left(grace.Id())
		away.Connected, self.Peers = false, []nix.Host{}
		expect(t, presence, "once both left", self, fleet.NodeStatus{Node: ada, Update: fleet.Unknown}, away)
	})
}

func TestWatchersLearnOfEveryChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &machine{system: oldSystem}
		presence := NewPresence(machado, members, m, m)
		run(t, presence, m, func(_ context.Context, listener fleet.Listener) {
			var end func()
			for _, step := range []struct {
				name string
				do   func()
			}{
				{"a node joined", func() { listener.Joined(ada.Id()) }},
				{"a node reported", func() { listener.Received(ada.Id(), report{System: oldSystem}.encode()) }},
				{"a switch began", func() { end = presence.Begin(fleet.Switching) }},
				{"the switch ended", func() { end() }},
				{"someone switched without ranka", func() { m.switchTo(newSystem); time.Sleep(checkInterval) }},
				{"a node left", func() { listener.Left(ada.Id()) }},
			} {
				_, changed := presence.Watch()
				step.do()
				synctest.Wait()
				select {
				case <-changed:
				default:
					t.Errorf("the watchers did not learn that %s", step.name)
				}
			}
			_, changed := presence.Watch()
			time.Sleep(2 * checkInterval)
			select {
			case <-changed:
				t.Error("the watchers were told of a change that did not happen")
			default:
			}
		})
	})
}

func TestBuilderRemembersTheLastUpdate(t *testing.T) {
	m := &machine{system: oldSystem}
	others := []fleet.NodeStatus{{Node: machado, Update: fleet.Unknown}, {Node: grace, Update: fleet.Unknown}}
	presence := NewPresence(ada, members, m, m)
	endBuilding := presence.Begin(fleet.Building)
	endSwitching := presence.Begin(fleet.Switching)
	presence.Built(fleet.Systems{"ada": newSystem})
	endBuilding()
	expect(t, presence, "while it switches", append([]fleet.NodeStatus{{Node: ada, Connected: true, Update: fleet.Outdated, Activity: fleet.Switching, Peers: []nix.Host{}}}, others...)...)
	m.switchTo(newSystem)
	endSwitching()
	updated := append([]fleet.NodeStatus{{Node: ada, Connected: true, Update: fleet.Updated, Peers: []nix.Host{}}}, others...)
	expect(t, presence, "once it switched", updated...)
	expect(t, NewPresence(ada, members, m, m), "after a restart", updated...)

	m.saved, m.broken = nil, true
	presence = NewPresence(ada, members, m, m)
	presence.Built(fleet.Systems{"ada": newSystem})
	expect(t, presence, "with a broken disk", updated...)
}

func TestFailedSwitchesAreTold(t *testing.T) {
	m := &machine{system: oldSystem}
	presence := NewPresence(ada, members, m, m)
	presence.Built(fleet.Systems{"ada": newSystem})
	presence.Switched(newSystem, errors.New("broken"))
	if status := presence.Status(); status[0].Update != fleet.Failed {
		t.Errorf("after a failed switch the builder is %q", status[0].Update)
	}
	if report := presence.ownReport(); report.Failed != newSystem {
		t.Errorf("the report tells %q failed", report.Failed)
	}
	presence.Switched(newSystem, nil)
	if status := presence.Status(); status[0].Update != fleet.Outdated {
		t.Errorf("after a switch that worked the builder is %q", status[0].Update)
	}

	run(t, NewPresence(machado, members, m, m), m, func(_ context.Context, listener fleet.Listener) {
		listener.Joined(ada.Id())
		listener.Received(ada.Id(), report{System: oldSystem, Failed: newSystem, Latest: fleet.Systems{"ada": newSystem}}.encode())
		listener.Received(ada.Id(), report{System: oldSystem, Failed: "not a path"}.encode())
	})
}

func TestNodeReportsItsChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &machine{system: oldSystem}
		presence := NewPresence(machado, members, m, m)
		expectSent := func(moment string, want ...report) {
			t.Helper()
			synctest.Wait()
			var messages []string
			for _, report := range want {
				messages = append(messages, string(report.encode()))
			}
			if sent := m.takeSent(); !slices.Equal(sent, messages) {
				t.Errorf("%s, sent %q, want %q", moment, sent, messages)
			}
		}
		peers := []fleet.NodeId{ada.Id()}
		run(t, presence, m, func(_ context.Context, listener fleet.Listener) {
			listener.Joined(ada.Id())
			expectSent("when a node joins", report{System: oldSystem, Connected: peers})
			end := presence.Begin(fleet.Switching)
			expectSent("when a switch begins", report{System: oldSystem, Connected: peers, Activity: fleet.Switching})
			m.switchTo(newSystem)
			end()
			expectSent("when the switch ends", report{System: newSystem, Connected: peers})
			time.Sleep(2 * checkInterval)
			expectSent("with nothing new")
			m.switchTo(oldSystem)
			time.Sleep(checkInterval)
			expectSent("after a switch without ranka", report{System: oldSystem, Connected: peers})
			listener.Joined(grace.Id())
			peers = append(peers, grace.Id())
			expectSent("when another node joins", report{System: oldSystem, Connected: peers})
			listener.Left(grace.Id())
			expectSent("when it leaves", report{System: oldSystem, Connected: peers[:1]})
		})
	})
}

func TestDepotsKeepTheLastUpdate(t *testing.T) {
	depot := fleet.Node{Name: "machado", PublicKey: ed25519.PublicKey("m"), Roles: []fleet.Role{fleet.Depot}}
	members := fleet.Fleet{ada, depot, grace}
	latest := fleet.Systems{"grace": newSystem}

	m := &machine{system: oldSystem}
	keeper := NewPresence(depot, members, m, m)
	run(t, keeper, m, func(_ context.Context, listener fleet.Listener) {
		listener.Joined(ada.Id())
		listener.Received(ada.Id(), report{System: oldSystem, Latest: latest}.encode())
		listener.Received(ada.Id(), report{System: newSystem, Latest: latest}.encode())
	})
	if !maps.Equal(m.saved, latest) || !maps.Equal(keeper.Latest(), latest) || !maps.Equal(keeper.ownReport().Latest, latest) {
		t.Errorf("the depot saved %v and knows %v", m.saved, keeper.Latest())
	}
	if again := NewPresence(depot, members, m, m); !maps.Equal(again.Latest(), latest) {
		t.Errorf("after a restart the depot knows %v", again.Latest())
	}
	m.broken = true
	run(t, NewPresence(depot, members, &machine{system: oldSystem}, m), m, func(_ context.Context, listener fleet.Listener) {
		listener.Received(ada.Id(), report{System: oldSystem, Latest: fleet.Systems{"grace": oldSystem}}.encode())
	})

	other := &machine{system: oldSystem}
	peasant := NewPresence(grace, members, other, other)
	run(t, peasant, other, func(_ context.Context, listener fleet.Listener) {
		listener.Joined(depot.Id())
		listener.Received(depot.Id(), report{System: oldSystem, Latest: latest}.encode())
		if !maps.Equal(peasant.Latest(), latest) {
			t.Errorf("with the builder away, a node learned %v from the depot", peasant.Latest())
		}
		listener.Joined(ada.Id())
		listener.Received(depot.Id(), report{System: oldSystem, Latest: fleet.Systems{"grace": oldSystem}}.encode())
		if !maps.Equal(peasant.Latest(), latest) {
			t.Errorf("with the builder there, a node learned %v from the depot", peasant.Latest())
		}
		listener.Received(grace.Id(), report{System: oldSystem, Latest: fleet.Systems{"grace": oldSystem}}.encode())
	})
}
