package updates

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

func node(name nix.Host, roles ...fleet.Role) fleet.Node {
	seed := []byte(strings.Repeat(string(name[0]), ed25519.SeedSize))
	return fleet.Node{Name: name, PublicKey: ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey), Roles: roles}
}

var (
	ada     = node("ada", fleet.Builder)
	machado = node("machado")
	grace   = node("grace")
	members = fleet.Fleet{ada, machado, grace}
)

func systemOf(host nix.Host) nix.StorePath {
	return nix.StorePath("/nix/store/" + strings.Repeat("a", 32) + "-" + string(host))
}

// world stands for Nix and the network, and records what happens to them.
// What is in broken fails.
type world struct {
	hosts  []nix.Host
	broken []string
	// keptLockErr is why the lock of the last update can't be used.
	keptLockErr error
	// stocking lets a node get the systems of others, as a depot does.
	stocking bool
	hold     chan struct{}

	mutex      sync.Mutex
	events     []string
	activities []string
	built      fleet.Systems
	switched   []string
	kept       []string
	signed     []string
	unsignable bool
}

func (w *world) record(event string) error {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.events = append(w.events, event)
	if slices.Contains(w.broken, event) {
		return errors.New("broken")
	}
	return nil
}

func (w *world) recorded() []string {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return slices.Clone(w.events)
}

func (w *world) UpdateLock(_ context.Context, flake nix.Flake, _ string) error {
	if w.hold != nil {
		<-w.hold
	}
	return errors.Join(checkPinned(flake), w.record("lock"))
}

func checkPinned(flake nix.Flake) error {
	if flake != "git+file:///fleet?rev=abc" {
		return errors.New("not the commit that was fetched")
	}
	return nil
}

func (w *world) Fetch(context.Context) (nix.Flake, error) {
	return "git+file:///fleet?rev=abc", w.record("fetch")
}

func (w *world) KeepLock(updated, lockFile string) error {
	return w.record("keep " + updated + " " + lockFile)
}

func (w *world) KeptLock(lockFile string) (string, error) {
	if w.keptLockErr != nil {
		return "", w.keptLockErr
	}
	return lockFile, nil
}

func (w *world) PushLock(_ context.Context, lockFile string) error {
	return w.record("push " + lockFile)
}

func (w *world) Hosts(context.Context, nix.Flake, string) ([]nix.Host, error) {
	return w.hosts, nil
}

func (w *world) BuildSystems(_ context.Context, flake nix.Flake, lockFile string, hosts []nix.Host) ([]nix.StorePath, error) {
	var paths []nix.StorePath
	for _, host := range hosts {
		if err := errors.Join(checkPinned(flake), w.record("build "+string(host)+" "+lockFile)); err != nil {
			return nil, err
		}
		paths = append(paths, systemOf(host))
	}
	return paths, nil
}

// Sign is recorded apart, since only a few tests care.
func (w *world) Sign(_ context.Context, path nix.StorePath, keyFile string) error {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.unsignable {
		return errors.New("no key")
	}
	w.signed = append(w.signed, string(path)+" "+keyFile)
	return nil
}

func (w *world) Send(ctx context.Context, path nix.StorePath, open func(context.Context) (io.ReadWriteCloser, error)) error {
	stream, err := open(ctx)
	if err != nil {
		return err
	}
	if to := stream.(streamTo); path != systemOf(to.host) && !w.stocking {
		return errors.New("the system of another host")
	}
	return nil
}

func (w *world) Receive(context.Context, io.ReadWriteCloser) error { return w.record("receive") }

// Keep is recorded apart, since only a few tests care.
func (w *world) Keep(host nix.Host, path nix.StorePath) error {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if path != systemOf(host) {
		return errors.New("the system of another host")
	}
	w.kept = append(w.kept, string(host))
	return nil
}

// streamTo stands for a stream to a node.
type streamTo struct {
	io.ReadWriteCloser
	host nix.Host
}

// wire is the network of the world, apart because both send.
type wire struct {
	fleet.Network
	*world
}

func (w wire) Run(context.Context, fleet.Listener) error { return nil }

func (w wire) Open(_ context.Context, to fleet.NodeId) (io.ReadWriteCloser, error) {
	for _, node := range members {
		if node.Id() == to {
			return streamTo{host: node.Name}, w.record("copy " + string(node.Name))
		}
	}
	return nil, fleet.ErrUnreachable
}

func (w wire) Send(to fleet.NodeId, message []byte) error {
	for _, node := range members {
		if node.Id() == to {
			return w.record("send " + string(node.Name) + " " + string(message))
		}
	}
	return fleet.ErrUnreachable
}

func (w *world) Activate(_ context.Context, system nix.StorePath) error {
	return w.record("activate " + string(system))
}

func (w *world) Current() (nix.StorePath, error) { return "", nil }

func (w *world) Begin(activity fleet.Activity) func() {
	w.tell("begin " + activity)
	return func() { w.tell("end " + activity) }
}

func (w *world) tell(change fleet.Activity) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.activities = append(w.activities, string(change))
}

func (w *world) Built(systems fleet.Systems) { w.built = systems }

func (w *world) Switched(system nix.StorePath, err error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.switched = append(w.switched, string(system)+" "+fmt.Sprint(err == nil))
}

func start(t *testing.T, self fleet.Node, members fleet.Fleet, w *world) *Updater {
	t.Helper()
	updater := New(self, members, "/lock", "/key", w, true, wire{world: w}, w, w, w, w)
	var running sync.WaitGroup
	ctx, cancel := context.WithCancel(t.Context())
	running.Go(func() { updater.Run(ctx) })
	t.Cleanup(func() { cancel(); running.Wait() })
	return updater
}

func eventually(t *testing.T, what string, happened func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !happened(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened", what)
		}
	}
}

func activateMessage(host nix.Host) string {
	return `{"kind":"activate","system":"` + string(systemOf(host)) + `"}`
}

func TestBuilderUpdatesTheFleet(t *testing.T) {
	hosts := []nix.Host{"ada", "machado", "grace", "capitu"}
	lockAndBuilds := []string{"fetch", "lock", "build ada /lock.new", "build machado /lock.new", "build grace /lock.new", "build capitu /lock.new"}
	sent := func(host nix.Host) []string {
		return []string{"copy " + string(host), "send " + string(host) + " " + activateMessage(host)}
	}
	undelivered := func(host nix.Host) []string {
		return []string{"send " + string(host) + ` {"kind":"undelivered","system":"` + string(systemOf(host)) + `"}`}
	}
	const keep = "keep /lock.new /lock"
	const push = "push /lock"
	own := "activate " + string(systemOf("ada"))
	tests := []struct {
		name   string
		hosts  []nix.Host
		broken []string
		want   []string
	}{
		{name: "every node", hosts: hosts, want: slices.Concat(lockAndBuilds, []string{keep, push}, sent("machado"), sent("grace"), []string{own})},
		{name: "a repository out of reach", hosts: hosts, broken: []string{"fetch"}, want: []string{"fetch"}},
		{name: "a refused push", hosts: hosts, broken: []string{push}, want: slices.Concat(lockAndBuilds, []string{keep, push}, sent("machado"), sent("grace"), []string{own})},
		{name: "a node out of reach", hosts: hosts, broken: []string{"copy machado"}, want: slices.Concat(lockAndBuilds, []string{keep, push}, sent("machado")[:1], undelivered("machado"), sent("grace"), []string{own})},
		{name: "an order that is not sent", hosts: hosts, broken: sent("grace"), want: slices.Concat(lockAndBuilds, []string{keep, push}, sent("machado"), sent("grace")[:1], undelivered("grace"), []string{own})},
		{name: "a node without a system", hosts: hosts[:2], want: slices.Concat(lockAndBuilds[:4], []string{keep, push}, sent("machado"), []string{own})},
		{name: "a broken build", hosts: hosts, broken: []string{"build machado /lock.new"}, want: lockAndBuilds[:4]},
		{name: "a lock that can't be kept", hosts: hosts, broken: []string{keep}, want: slices.Concat(lockAndBuilds, []string{keep})},
		{name: "a broken lock", hosts: hosts, broken: []string{"lock"}, want: []string{"fetch", "lock"}},
		{name: "a broken switch", hosts: hosts[:1], broken: []string{own}, want: []string{"fetch", "lock", "build ada /lock.new", keep, push, own}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w := &world{hosts: test.hosts, broken: test.broken}
			updater := start(t, ada, members, w)

			if err := updater.Update(); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the end of the update", func() bool { return !updater.updating.Load() })

			got := w.recorded()
			if len(got) > 0 && slices.Contains(test.want, own) && got[len(got)-1] != own {
				t.Errorf("the builder did not switch last: %q", got)
			}
			slices.Sort(got)
			slices.Sort(test.want)
			if !slices.Equal(got, test.want) {
				t.Errorf("did %q, want %q", got, test.want)
			}
		})
	}
}

func TestBuilderPublishesTheRepositoryAsItIs(t *testing.T) {
	for _, broken := range []bool{false, true} {
		w := &world{hosts: []nix.Host{"ada", "machado"}}
		want := []string{"fetch", "build ada /lock", "build machado /lock"}
		if broken {
			w.broken = want[2:]
		} else {
			want = append(want, "copy machado", "send machado "+activateMessage("machado"), "activate "+string(systemOf("ada")))
		}
		updater := start(t, ada, members, w)
		if err := updater.Publish(); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the end of the publication", func() bool { return !updater.updating.Load() })
		if got := w.recorded(); !slices.Equal(got, want) {
			t.Errorf("did %q, want %q", got, want)
		}
	}
}

func TestBuilderPublishesWithALockThatMatchesTheFlake(t *testing.T) {
	unreadable := errors.New("unreadable")
	tests := []struct {
		name  string
		err   error
		want  []string
		fails error
	}{
		{name: "a stale lock", err: nix.ErrStaleLock, want: []string{"fetch", "build ada ", "activate " + string(systemOf("ada"))}},
		{name: "an unreadable lock", err: unreadable, want: []string{"fetch"}, fails: unreadable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w := &world{hosts: []nix.Host{"ada"}, keptLockErr: test.err}
			updater := New(ada, members, "/lock", "/key", w, true, wire{world: w}, w, w, w, w)
			if err := updater.carryOut(t.Context(), kindPublish); !errors.Is(err, test.fails) {
				t.Errorf("the publication gave %v, want %v", err, test.fails)
			}
			if got := w.recorded(); !slices.Equal(got, test.want) {
				t.Errorf("did %q, want %q", got, test.want)
			}
		})
	}
}

func TestBuilderKeepsTheLockToItself(t *testing.T) {
	w := &world{hosts: []nix.Host{"ada"}}
	updater := New(ada, members, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	if err := updater.carryOut(t.Context(), kindUpdate); err != nil {
		t.Fatal(err)
	}
	if want := []string{"fetch", "lock", "build ada /lock.new", "keep /lock.new /lock", "activate " + string(systemOf("ada"))}; !slices.Equal(w.recorded(), want) {
		t.Errorf("did %q, want %q", w.recorded(), want)
	}
}

func TestUpdaterTellsItsProgress(t *testing.T) {
	builder := &world{hosts: []nix.Host{"ada", "machado"}}
	updater := start(t, ada, members, builder)
	if err := updater.Update(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end of the update", func() bool { return !updater.updating.Load() })
	if want := []string{"begin building", "begin sending", "begin switching", "end switching", "end sending", "end building"}; !slices.Equal(builder.activities, want) {
		t.Errorf("the builder told %q, want %q", builder.activities, want)
	}
	if want := (fleet.Systems{"ada": systemOf("ada"), "machado": systemOf("machado")}); !maps.Equal(builder.built, want) {
		t.Errorf("the builder built %v, want %v", builder.built, want)
	}
	if want := []string{string(systemOf("ada")) + " true"}; !slices.Equal(builder.switched, want) {
		t.Errorf("the builder told its switches as %q, want %q", builder.switched, want)
	}

	peasant := &world{}
	New(machado, members, "", "", nil, false, wire{world: peasant}, peasant, peasant, peasant, peasant).Serve(t.Context(), ada, nil)
	if want := []string{"begin receiving", "end receiving"}; !slices.Equal(peasant.activities, want) {
		t.Errorf("the other node told %q, want %q", peasant.activities, want)
	}
}

func TestBuilderDropsOrdersWhileUpdating(t *testing.T) {
	w := &world{hosts: []nix.Host{"ada"}, hold: make(chan struct{})}
	updater := start(t, ada, members, w)

	if err := updater.Update(); err != nil {
		t.Fatal(err)
	}
	if err := updater.Update(); !errors.Is(err, ErrBusy) {
		t.Errorf("a second Update = %v, want ErrBusy", err)
	}
	updater.Receive(machado, message{Kind: kindUpdate}.encode())
	close(w.hold)
	eventually(t, "the end of the update", func() bool { return !updater.updating.Load() })

	updater.Receive(machado, message{Kind: kindUpdate}.encode())
	eventually(t, "a second update", func() bool {
		return len(w.recorded()) == 12 && !updater.updating.Load()
	})
}

func TestOtherNodesAskTheBuilder(t *testing.T) {
	order := `send ada {"kind":"update"}`
	w := &world{}
	if err := start(t, machado, members, w).Update(); err != nil || !slices.Equal(w.recorded(), []string{order}) {
		t.Errorf("Update = %v, did %q", err, w.recorded())
	}
	w = &world{}
	if err := start(t, machado, members, w).Publish(); err != nil || !slices.Equal(w.recorded(), []string{`send ada {"kind":"publish"}`}) {
		t.Errorf("Publish = %v, did %q", err, w.recorded())
	}
	if err := start(t, machado, members, &world{broken: []string{order}}).Update(); err == nil {
		t.Error("Update gave no error with the builder unreachable")
	}
	if err := start(t, machado, fleet.Fleet{machado}, &world{}).Update(); err == nil {
		t.Error("Update gave no error without a builder")
	}
}

func TestNodeSwitchesOnlyToWhatTheBuilderSends(t *testing.T) {
	w := &world{}
	updater := New(machado, members, "", "", nil, false, wire{world: w}, w, w, w, w)
	for _, ignored := range []struct {
		from    fleet.Node
		content string
	}{
		{grace, activateMessage("grace")},
		{ada, `{"kind":"update"}`},
		{ada, `{"kind":"publish"}`},
		{ada, `{"kind":"activate","system":"/tmp/system"}`},
		{ada, `{"kind":"conquer"}`},
		{ada, "hello"},
	} {
		if err := updater.receive(ignored.from, []byte(ignored.content)); err == nil {
			t.Errorf("accepted %s from %s", ignored.content, ignored.from.Name)
		}
		updater.Receive(ignored.from, []byte(ignored.content))
	}
	updater.Receive(ada, []byte(activateMessage("old")))
	updater.Receive(ada, []byte(activateMessage("machado")))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); updater.Run(ctx) }()
	eventually(t, "the switch", func() bool { return len(w.recorded()) > 0 })
	cancel()
	<-done

	if want := []string{"activate " + string(systemOf("machado"))}; !slices.Equal(w.recorded(), want) {
		t.Errorf("did %q, want %q", w.recorded(), want)
	}
}

func TestOnlyTheBuilderReachesTheStore(t *testing.T) {
	w := &world{broken: []string{"receive"}}
	updater := New(machado, members, "", "", nil, false, wire{world: w}, w, w, w, w)

	updater.Serve(t.Context(), grace, nil)
	if got := w.recorded(); len(got) != 0 {
		t.Errorf("a node that is not the builder made this one %q", got)
	}
	updater.Serve(t.Context(), ada, nil)
	if got := w.recorded(); !slices.Equal(got, []string{"receive"}) {
		t.Errorf("did %q for the builder", got)
	}
}

func TestBuilderStocksTheDepots(t *testing.T) {
	depot := node("machado", fleet.Depot)
	w := &world{hosts: []nix.Host{"ada", "machado", "grace"}, stocking: true}
	updater := New(ada, fleet.Fleet{ada, depot, grace}, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	if err := updater.carryOut(t.Context(), kindPublish); err != nil {
		t.Fatal(err)
	}
	got := w.recorded()
	for _, want := range []string{
		`send machado {"kind":"keep","system":"` + string(systemOf("ada")) + `","host":"ada"}`,
		`send machado {"kind":"keep","system":"` + string(systemOf("grace")) + `","host":"grace"}`,
		"send machado " + activateMessage("machado"),
		"send grace " + activateMessage("grace"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("did not %q: %q", want, got)
		}
	}
	slices.Sort(w.kept)
	if want := []string{"ada", "grace", "machado"}; !slices.Equal(w.kept, want) {
		t.Errorf("the builder kept %q, want %q", w.kept, want)
	}

	w = &world{hosts: []nix.Host{"ada", "grace"}, broken: []string{"copy machado"}}
	updater = New(ada, fleet.Fleet{ada, depot, grace}, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	updater.stock(t.Context(), depot, fleet.Systems{"grace": systemOf("grace")})
	if slices.ContainsFunc(w.recorded(), func(event string) bool { return strings.Contains(event, "keep") }) {
		t.Errorf("told the depot to keep a system it did not get: %q", w.recorded())
	}
}

func TestDepotsKeepAndSupply(t *testing.T) {
	depot := node("machado", fleet.Depot)
	members := fleet.Fleet{ada, depot, grace}
	keep := func(host nix.Host) []byte {
		return message{Kind: kindKeep, System: systemOf(host), Host: host}.encode()
	}

	w := &world{}
	keeper := New(depot, members, "", "", nil, false, wire{world: w}, w, w, w, w)
	keeper.Receive(ada, keep("grace"))
	keeper.Receive(grace, keep("ada"))
	keeper.Receive(ada, message{Kind: kindKeep, System: systemOf("ada")}.encode())
	if want := []string{"grace"}; !slices.Equal(w.kept, want) {
		t.Errorf("the depot kept %q, want %q", w.kept, want)
	}
	peasant := &world{}
	New(grace, members, "", "", nil, false, wire{world: peasant}, peasant, peasant, peasant, peasant).Receive(ada, keep("grace"))
	if len(peasant.kept) != 0 {
		t.Errorf("a node that is not a depot kept %q", peasant.kept)
	}

	receiver := start(t, grace, members, peasant)
	receiver.Receive(depot, []byte(activateMessage("grace")))
	eventually(t, "the switch to what a depot sent", func() bool {
		return slices.Contains(peasant.recorded(), "activate "+string(systemOf("grace")))
	})
	receiver.Serve(t.Context(), depot, nil)
	if !slices.Contains(peasant.recorded(), "receive") {
		t.Error("refused a stream from a depot")
	}
}

// watcher stands for the status as Presence sees it.
type watcher struct {
	mutex   sync.Mutex
	status  fleet.Status
	changed chan struct{}
}

func (w *watcher) watch() (fleet.Status, <-chan struct{}) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return slices.Clone(w.status), w.changed
}

func (w *watcher) set(status ...fleet.NodeStatus) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	w.status = status
	close(w.changed)
	w.changed = make(chan struct{})
}

func TestSuppliersSendTheNodesBehindTheirSystem(t *testing.T) {
	depot := node("machado", fleet.Depot)
	members := fleet.Fleet{ada, depot, grace}
	latest := func() fleet.Systems { return fleet.Systems{"grace": systemOf("grace")} }
	behind := fleet.NodeStatus{Node: grace, Connected: true, Update: fleet.Outdated, Since: time.Unix(1, 0)}
	back := behind
	back.Since = time.Unix(2, 0)
	sentTo := func(w *world) int {
		return len(slices.DeleteFunc(w.recorded(), func(event string) bool { return event != "send grace "+activateMessage("grace") }))
	}
	run := func(self fleet.Node, w *world, first ...fleet.NodeStatus) *watcher {
		watched := &watcher{status: first, changed: make(chan struct{})}
		updater := New(self, members, "", "", nil, false, wire{world: w}, w, w, w, w)
		ctx, cancel := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { updater.CatchUp(ctx, watched.watch, latest) })
		t.Cleanup(func() { cancel(); running.Wait() })
		return watched
	}

	builder := &world{}
	watched := run(ada, builder, fleet.NodeStatus{Node: ada, Connected: true}, behind)
	eventually(t, "the builder sending a node behind its system", func() bool { return sentTo(builder) == 1 })
	watched.set(fleet.NodeStatus{Node: ada, Connected: true}, behind)
	watched.set(fleet.NodeStatus{Node: ada, Connected: true}, back)
	eventually(t, "a second sending once the node came back", func() bool { return sentTo(builder) == 2 })

	keeper := &world{}
	watched = run(depot, keeper, fleet.NodeStatus{Node: depot, Connected: true}, fleet.NodeStatus{Node: ada, Connected: true}, behind)
	watched.set(fleet.NodeStatus{Node: depot, Connected: true}, fleet.NodeStatus{Node: ada}, behind)
	eventually(t, "the depot sending a node behind its system", func() bool { return sentTo(keeper) == 1 })

	peasant := &world{}
	watched = run(grace, peasant, fleet.NodeStatus{Node: grace, Connected: true}, fleet.NodeStatus{Node: ada}, fleet.NodeStatus{Node: depot})
	watched.set(fleet.NodeStatus{Node: grace, Connected: true, Update: fleet.Outdated}, fleet.NodeStatus{Node: ada}, fleet.NodeStatus{Node: depot})
	if len(peasant.recorded()) != 0 {
		t.Errorf("a node that supplies nothing did %q", peasant.recorded())
	}
}

func TestBuilderSignsWhatItSends(t *testing.T) {
	w := &world{hosts: []nix.Host{"ada", "machado"}}
	updater := New(ada, members, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	if err := updater.carryOut(t.Context(), kindPublish); err != nil {
		t.Fatal(err)
	}
	if want := []string{string(systemOf("ada")) + " /key", string(systemOf("machado")) + " /key"}; !slices.Equal(w.signed, want) {
		t.Errorf("signed %q, want %q", w.signed, want)
	}

	w = &world{hosts: []nix.Host{"ada", "machado"}, unsignable: true}
	updater = New(ada, members, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	if err := updater.carryOut(t.Context(), kindPublish); err == nil || slices.ContainsFunc(w.recorded(), func(event string) bool { return strings.HasPrefix(event, "copy") }) {
		t.Errorf("sent unsigned systems: %v, %q", err, w.recorded())
	}
}

func TestNodesLearnOfASystemThatDidNotArrive(t *testing.T) {
	w := &world{hosts: []nix.Host{"ada", "machado"}, broken: []string{"copy machado"}}
	updater := New(ada, members, "/lock", "/key", w, false, wire{world: w}, w, w, w, w)
	if err := updater.deliver(t.Context(), machado, systemOf("machado")); err == nil {
		t.Error("deliver gave no error")
	}
	if want := `send machado {"kind":"undelivered","system":"` + string(systemOf("machado")) + `"}`; !slices.Contains(w.recorded(), want) {
		t.Errorf("did not tell the node: %q", w.recorded())
	}

	peasant := &world{}
	receiver := New(machado, members, "", "", nil, false, wire{world: peasant}, peasant, peasant, peasant, peasant)
	receiver.Receive(grace, []byte(`{"kind":"undelivered","system":"`+string(systemOf("machado"))+`"}`))
	receiver.Receive(ada, []byte(`{"kind":"undelivered","system":"`+string(systemOf("machado"))+`"}`))
	if want := []string{string(systemOf("machado")) + " false"}; !slices.Equal(peasant.switched, want) {
		t.Errorf("the node told %q, want %q", peasant.switched, want)
	}
}
