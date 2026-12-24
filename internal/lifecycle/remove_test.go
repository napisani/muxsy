package lifecycle

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
)

// fakeClient is this host's multiplexer. It logs into one list with the hooks
// and the participants, so a test sees one ordered history; the embedded
// Backend is nil, so an operation a Removal never uses panics.
type fakeClient struct {
	*muxtest.Backend
	current      string
	sessions     []mux.Session
	switchErrors map[string]error
	createID     string
	createErr    error
	shown        string
	killErrors   map[string]error
	gone         map[string]bool
	paths        []string
	pathsErr     error
	operations   []string
	// clients are the clients named to CurrentSession and SwitchClient.
	clients []mux.ClientID
}

func (f *fakeClient) Caps() mux.Caps {
	return mux.Caps{Sessions: true, SwitchClient: true}
}
func (f *fakeClient) Snapshot(context.Context) (mux.Topology, error) {
	return mux.Topology{Sessions: f.sessions}, nil
}
func (f *fakeClient) CurrentSession(_ context.Context, client mux.ClientID) (mux.SessionID, error) {
	f.clients = append(f.clients, client)
	return mux.SessionID(f.current), nil
}

func (f *fakeClient) SwitchClient(_ context.Context, client mux.ClientID, id mux.SessionID) error {
	f.clients = append(f.clients, client)
	f.operations = append(f.operations, "switch "+string(id))
	if err := f.switchErrors[string(id)]; err != nil {
		return err
	}
	f.current = string(id)
	return nil
}

// CreateSession logs a named Session by its name and the unnamed fallback by
// its directory.
func (f *fakeClient) CreateSession(_ context.Context, spec mux.SessionSpec) (mux.SessionID, string, error) {
	if spec.Name == "" {
		f.operations = append(f.operations, "create "+spec.Dir)
		return mux.SessionID(f.createID), "", f.createErr
	}
	f.operations = append(f.operations, "create "+spec.Name)
	shown := spec.Name
	if f.shown != "" {
		shown = f.shown
	}
	return "$new", shown, f.createErr
}
func (f *fakeClient) KillSession(_ context.Context, id mux.SessionID) error {
	f.operations = append(f.operations, "kill "+string(id))
	return f.killErrors[string(id)]
}
func (f *fakeClient) SessionName(_ context.Context, id mux.SessionID) (string, error) {
	if f.gone[string(id)] {
		return "", mux.ErrSessionGone
	}
	return "s" + string(id), nil
}
func (f *fakeClient) PanePaths(context.Context, mux.SessionID) ([]string, error) {
	return f.paths, f.pathsErr
}

// fakeBlocks are the stored removal blocks, by session.
type fakeBlocks map[mux.SessionID]string

func (f fakeBlocks) RemovalBlocked(_ context.Context, id mux.SessionID) (string, error) {
	return f[id], nil
}

// fakeViewers logs each park into the shared history.
type fakeViewers struct {
	operations *[]string
	err        error
}

func (f fakeViewers) Park(_ context.Context, id mux.SessionID) error {
	*f.operations = append(*f.operations, "park "+string(id))
	return f.err
}

// fakeWorktrees reports each release on its channel: release runs in the
// background.
type fakeWorktrees struct{ released chan mux.SessionID }

func (f fakeWorktrees) Released(_ context.Context, gone mux.SessionID) []string {
	f.released <- gone
	return []string{"released"}
}

// fakeHooks records each lifecycle event in the shared operations list and
// answers with the scripted result for it.
type fakeHooks struct {
	operations *[]string
	events     []Subject
	results    map[string]hook.Result
	// during runs while the named event's hooks run.
	during map[string]func()
}

func (f *fakeHooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := make([]hook.Result, len(payloads))
	for index, payload := range payloads {
		// SAFETY: hook.TableOf builds the payload from the event's struct:
		// host and the session's fields are strings, paths a []string.
		session := payload["session"].(hook.Table)
		// SAFETY: as above.
		event := Subject{Host: host.Name(payload["host"].(string)), ID: session["id"].(string), Name: session["name"].(string)}
		// SAFETY: as above.
		if paths := payload["paths"].([]string); len(paths) > 0 {
			event.PanePaths = paths
		}
		f.events = append(f.events, event)
		*f.operations = append(*f.operations, string(event.Host)+" "+strings.TrimPrefix(spec.Name, "session.")+" "+event.Name)
		if during := f.during[spec.Name]; during != nil {
			during()
		}
		results[index] = f.results[spec.Name]
	}
	return results
}

// script sets what the hooks of one lifecycle event answer.
func (f *fakeHooks) script(event hook.Event[Subject, Fields], result hook.Result) {
	if f.results == nil {
		f.results = make(map[string]hook.Result)
	}
	f.results[event.Name] = result
}

type fakeLoader struct {
	current snapshot.Snapshot
	err     error
	loads   *int
}

func (loader fakeLoader) Load() (snapshot.Snapshot, error) {
	if loader.loads != nil {
		*loader.loads++
	}
	return loader.current, loader.err
}

func session(id, name string) snapshot.Session {
	return snapshot.Session{Host: host.Local, ID: id, Name: name}
}

func remote(id, name string) snapshot.Session {
	return snapshot.Session{Host: "supermicro", ID: id, Name: name}
}

// fixture is a Manager over client, with hooks, blocks, viewers and
// worktrees whose fakes log into client's history.
func fixture(client *fakeClient, loader SnapshotLoader) *Manager {
	if loader == nil {
		loader = fakeLoader{}
	}
	return NewManager(Deps{
		Multiplexer: client, Snapshots: loader, Logger: slog.New(slog.DiscardHandler),
		Hooks:     &fakeHooks{operations: &client.operations},
		Blocks:    fakeBlocks{},
		Viewers:   fakeViewers{operations: &client.operations},
		Worktrees: fakeWorktrees{released: make(chan mux.SessionID, 4)},
		Home:      func() string { return "/home/user" },
	})
}

// SAFETY: fixture builds every Manager with fakeHooks.
func hooksOf(manager *Manager) *fakeHooks { return manager.hooks.(*fakeHooks) }

func releasedBy(manager *Manager) chan mux.SessionID {
	// SAFETY: fixture builds every Manager with fakeWorktrees.
	return manager.worktrees.(fakeWorktrees).released
}

func TestSessionRemovalBlockRefusesBeforeClientHandoff(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	manager.blocks = fakeBlocks{"$1": "important work, do not close"}
	outcome := manager.Remove(snapshot.Session{Host: host.Local, ID: "$1", Name: "renamed", Category: "Parked"}, nil, "")
	if outcome.Failure == "" || len(client.operations) != 0 {
		t.Fatalf("outcome=%+v operations=%v", outcome, client.operations)
	}
}

func TestASessionBlockedDuringItsRemovingHookIsKept(t *testing.T) {
	client := &fakeClient{}
	manager := fixture(client, nil)
	blocks := fakeBlocks{}
	manager.blocks = blocks
	hooksOf(manager).during = map[string]func(){SessionRemoving.Name: func() {
		blocks["$1"] = "keep this session"
	}}
	result := manager.Remove(session("$1", "busy"), nil, mux.NoClient)
	if !strings.Contains(result.Failure, "keep this session") || slices.Contains(client.operations, "kill $1") {
		t.Fatalf("result=%+v operations=%v", result, client.operations)
	}
}

// killFlag is a multiplexer that says when a Session was killed.
type killFlag struct {
	*fakeClient
	killed atomic.Bool
}

func (k *killFlag) KillSession(ctx context.Context, id mux.SessionID) error {
	k.killed.Store(true)
	return k.fakeClient.KillSession(ctx, id)
}

// parkHook runs during while a removal parks viewers, between its final
// block check and the kill.
type parkHook struct{ during func() }

func (p parkHook) Park(context.Context, mux.SessionID) error { p.during(); return nil }

// A block set while a removal is between its final check and the kill waits
// for the kill: it can no longer stop a removal it would only race.
func TestABlockSetDuringAKillWaitsForIt(t *testing.T) {
	client := &killFlag{fakeClient: &fakeClient{}}
	manager := fixture(client.fakeClient, nil)
	manager.client = client
	var killedFirst atomic.Bool
	set := make(chan struct{})
	manager.viewers = parkHook{during: func() {
		go func() {
			_ = manager.HoldKills(func() error {
				killedFirst.Store(client.killed.Load())
				return nil
			})
			close(set)
		}()
		select {
		case <-set:
		case <-time.After(100 * time.Millisecond):
		}
	}}
	if result := manager.Remove(session("$1", "busy"), nil, mux.NoClient); result.Failure != "" {
		t.Fatalf("result=%+v", result)
	}
	<-set
	if !killedFirst.Load() {
		t.Fatal("a block was set between the removal's final check and its kill")
	}
}

func TestCategoryDoesNotDetermineRemovalPolicy(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	outcome := manager.Remove(snapshot.Session{Host: host.Local, ID: "$2", Name: "ordinary", Category: "Custom"}, nil, "")
	want := []string{"local removing ordinary", "park $2", "kill $2", "local removed ordinary"}
	if outcome.Failure != "" || !reflect.DeepEqual(client.operations, want) {
		t.Fatalf("outcome=%+v operations=%v", outcome, client.operations)
	}
}

func TestRemoveHandsOffTheNamedClient(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	removed := manager.Remove(session("$1", "current"), []snapshot.Session{session("$2", "recent")}, "/dev/ttys007")
	if removed.Failure != "" || removed.Ref != (host.Ref{Host: host.Local, ID: "$1"}) {
		t.Fatalf("removed=%+v", removed)
	}
	for _, named := range client.clients {
		if named != "/dev/ttys007" {
			t.Fatalf("clients=%q", client.clients)
		}
	}
	if len(client.clients) < 2 || client.operations[0] != "switch $2" {
		t.Fatalf("clients=%q operations=%v", client.clients, client.operations)
	}
}

func TestRemoveCurrentSessionHandsOffFirst(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	if _, err := manager.remove(session("$1", "current"), []snapshot.Session{session("$2", "recent")}, ""); err != nil {
		t.Fatal(err)
	}
	want := []string{"switch $2", "local removing current", "park $1", "kill $1", "local removed current"}
	if !reflect.DeepEqual(client.operations, want) {
		t.Fatalf("operations = %#v, want %#v", client.operations, want)
	}
}

func TestRemoveTriesNextHandoffCandidate(t *testing.T) {
	client := &fakeClient{current: "$1", switchErrors: map[string]error{"$2": errors.New("gone")}}
	manager := fixture(client, nil)
	candidates := []snapshot.Session{session("$2", "gone"), session("$3", "available")}
	if _, err := manager.remove(session("$1", "current"), candidates, ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(client.operations[:2], []string{"switch $2", "switch $3"}) {
		t.Fatalf("operations = %#v", client.operations)
	}
}

func TestRemoveNeverHandsOffToAnotherReservedTarget(t *testing.T) {
	client := &fakeClient{current: "$1", createID: "$9"}
	manager := fixture(client, nil)
	manager.removing[host.Ref{Host: host.Local, ID: "$2"}] = struct{}{}
	if _, err := manager.remove(session("$1", "current"), []snapshot.Session{session("$2", "also removing")}, ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(client.operations[:2], []string{"create /home/user", "switch $9"}) {
		t.Fatalf("operations = %#v", client.operations)
	}
}

func TestRemoveAbortsBeforeCleanupWhenHandoffFails(t *testing.T) {
	client := &fakeClient{current: "$1", createID: "$9", switchErrors: map[string]error{"$9": errors.New("switch failed")}}
	manager := fixture(client, nil)
	if _, err := manager.remove(session("$1", "only"), nil, ""); err == nil {
		t.Fatal("remove() error = nil")
	}
	want := []string{"create /home/user", "switch $9", "kill $9"}
	if !reflect.DeepEqual(client.operations, want) {
		t.Fatalf("operations = %#v, want %#v", client.operations, want)
	}
}

func TestRemoveReportsFallbackRollbackFailure(t *testing.T) {
	client := &fakeClient{
		current: "$1", createID: "$9",
		switchErrors: map[string]error{"$9": errors.New("switch failed")},
		killErrors:   map[string]error{"$9": errors.New("rollback failed")},
	}
	manager := fixture(client, nil)
	_, err := manager.remove(session("$1", "only"), nil, "")
	for _, want := range []error{client.switchErrors["$9"], client.killErrors["$9"]} {
		if !errors.Is(err, want) {
			t.Fatalf("remove() error = %v, want %q", err, want)
		}
	}
}

func TestRemoveStopsWhenAHookCancels(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	hooksOf(manager).script(SessionRemoving, hook.Result{Veto: "worktree is dirty"})
	_, err := manager.remove(session("$2", " feature"), nil, "")
	var veto *hook.VetoError
	if !errors.As(err, &veto) || veto.Reason != "worktree is dirty" {
		t.Fatalf("remove() error = %v", err)
	}
	if !reflect.DeepEqual(client.operations, []string{"local removing  feature"}) {
		t.Fatalf("operations = %#v", client.operations)
	}
}

func TestARemovalRefreshesAndReportsItsHooksVeto(t *testing.T) {
	client := &fakeClient{current: "$9"}
	loader := fakeLoader{current: snapshot.Snapshot{Visible: []snapshot.Session{session("$3", "remaining")}}}
	manager := fixture(client, loader)
	hooksOf(manager).script(SessionRemoving, hook.Result{Veto: "cleanup failed"})
	outcome := manager.Remove(session("$1", "first"), nil, "")
	if !outcome.Refreshed || len(outcome.Current.Visible) != 1 || !strings.Contains(outcome.Failure, "cleanup failed") {
		t.Fatalf("outcome=%#v", outcome)
	}
}

func TestOutcomeReportsSessionThatStillExists(t *testing.T) {
	current := snapshot.Snapshot{All: []snapshot.Session{session("$1", "target")}}
	manager := fixture(&fakeClient{current: "$9"}, fakeLoader{current: current})
	outcome := manager.Remove(session("$1", "target"), nil, "")
	if !strings.Contains(outcome.Failure, "still exists") {
		t.Fatalf("outcome=%#v", outcome)
	}
}

func TestRemoveTreatsAlreadyAbsentTargetAsSuccess(t *testing.T) {
	client := &fakeClient{current: "$1", gone: map[string]bool{"$2": true}}
	manager := fixture(client, nil)
	if _, err := manager.remove(session("$2", " feature"), nil, ""); err != nil || len(client.operations) != 0 {
		t.Fatalf("err=%v operations=%#v", err, client.operations)
	}
}

// Another host's Session is removed by that host's daemon, which the call is
// forwarded to; this Manager touches nothing.
func TestAnotherHostsSessionIsNotThisManagersToRemove(t *testing.T) {
	client := &fakeClient{current: "$1"}
	var loads int
	manager := fixture(client, fakeLoader{loads: &loads})
	outcome := manager.Remove(remote("$3", "homelab"), []snapshot.Session{session("$1", "main")}, "")
	if outcome.Failure == "" || len(client.operations) != 0 || loads != 1 {
		t.Fatalf("outcome=%#v operations=%#v loads=%d", outcome, client.operations, loads)
	}
}

func TestRemovalWithNothingAroundItOnlyKillsTheSession(t *testing.T) {
	client := &fakeClient{current: "$1", paths: []string{"/work/tree"}}
	manager := NewManager(Deps{Multiplexer: client, Snapshots: fakeLoader{}, Logger: slog.New(slog.DiscardHandler)})
	outcome := manager.Remove(session("$2", "ordinary"), nil, "")
	if outcome.Failure != "" || !reflect.DeepEqual(client.operations, []string{"kill $2"}) {
		t.Fatalf("outcome=%+v operations=%v", outcome, client.operations)
	}
}

func TestHooksReceiveThePanePathsAndTheHostOfTheSession(t *testing.T) {
	client := &fakeClient{current: "$1", paths: []string{"/work/tree", "/work/tree/sub"}}
	manager := fixture(client, nil)
	manager.Remove(session("$2", "feature"), nil, "")
	want := Subject{Host: host.Local, ID: "$2", Name: "feature", PanePaths: []string{"/work/tree", "/work/tree/sub"}}
	events := hooksOf(manager).events
	if len(events) != 2 || !reflect.DeepEqual(events[0], want) || !reflect.DeepEqual(events[1], want) {
		t.Fatalf("events=%#v want both %#v", events, want)
	}
}

func TestHookWarningsReachTheOutcomeWithoutFailingTheRemoval(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	hooks := hooksOf(manager)
	hooks.script(SessionRemoving, hook.Result{Warnings: []string{"init.lua:4: boom"}})
	hooks.script(SessionRemoved, hook.Result{Warnings: []string{"timed out"}})
	outcome := manager.Remove(session("$2", "feature"), nil, "")
	want := []string{"init.lua:4: boom", "timed out"}
	if outcome.Failure != "" || !reflect.DeepEqual(outcome.Warnings, want) {
		t.Fatalf("outcome=%+v", outcome)
	}
}

func TestRemovedHooksDoNotRunWhenTheSessionSurvives(t *testing.T) {
	client := &fakeClient{current: "$1", killErrors: map[string]error{"$2": errors.New("kill failed")}}
	manager := fixture(client, nil)
	outcome := manager.Remove(session("$2", "feature"), nil, "")
	if outcome.Failure == "" || !reflect.DeepEqual(client.operations, []string{"local removing feature", "park $2", "kill $2"}) {
		t.Fatalf("outcome=%+v operations=%v", outcome, client.operations)
	}
}

// A viewer left unparked is moved later by Reconcile, so it does not stop the
// Removal.
func TestAViewerThatCannotBeParkedOnlyWarns(t *testing.T) {
	client := &fakeClient{current: "$1"}
	manager := fixture(client, nil)
	manager.viewers = fakeViewers{operations: &client.operations, err: errors.New("no landing session")}
	outcome := manager.Remove(session("$2", "feature"), nil, "")
	if outcome.Failure != "" || !slices.Contains(client.operations, "kill $2") {
		t.Fatalf("outcome=%+v operations=%v", outcome, client.operations)
	}
}

func TestAKilledSessionsWorktreesAreReleasedOnlyOnceItIsGone(t *testing.T) {
	client := &fakeClient{current: "$1", killErrors: map[string]error{"$3": errors.New("kill failed")}}
	manager := fixture(client, nil)
	if outcome := manager.Remove(session("$2", "feature"), nil, ""); outcome.Failure != "" {
		t.Fatal(outcome.Failure)
	}
	select {
	case released := <-releasedBy(manager):
		if released != "$2" {
			t.Fatalf("released %s", released)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the killed session's worktrees were not released")
	}
	hooksOf(manager).script(SessionRemoving, hook.Result{Veto: "not yet"})
	manager.Remove(session("$4", "kept"), nil, "")
	hooksOf(manager).script(SessionRemoving, hook.Result{})
	manager.Remove(session("$3", "survives"), nil, "")
	select {
	case released := <-releasedBy(manager):
		t.Fatalf("released %s, which is still alive", released)
	case <-time.After(100 * time.Millisecond):
	}
}
