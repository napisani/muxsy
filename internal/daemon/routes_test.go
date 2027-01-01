package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/relay"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
)

// The methods hello advertises are the ones the registry serves, with the
// two that answer with a follow-up on their connection.
func TestEveryAdvertisedMethodIsRouted(t *testing.T) {
	served := []string{api.MethodSubscribe, api.MethodPairRevoke}
	for name := range routes {
		served = append(served, name)
	}
	slices.Sort(served)
	advertised := slices.Sorted(slices.Values(api.Methods))
	if !slices.Equal(served, advertised) {
		t.Fatalf("served %v\nadvertised %v", served, advertised)
	}
}

// What an agent changes through the daemon is recorded.
func TestEveryChangeIsAudited(t *testing.T) {
	for name, route := range routes {
		if route.changes && !route.audited {
			t.Errorf("%s changes the list but is not audited", name)
		}
	}
}

func TestOnlyPeopleMayRestoreOrDiscardEvenThroughTheCLI(t *testing.T) {
	s := &Server{deps: Deps{Self: "here", Agents: agents.NewTracker(kinds.All(), map[string]agents.Agent{
		"a1": {PID: 4242, State: agents.Settled},
	}, 1, time.Now)}}
	local := context.WithValue(t.Context(), peerKey{}, []int{9001, 4242, 1})
	peer := context.WithValue(t.Context(), pairingKindKey{}, api.PairPeer)
	for _, method := range []string{api.MethodRestoreRun, api.MethodRestoreDiscard} {
		for _, test := range []struct {
			ctx    context.Context
			params string
		}{
			{local, `{}`},
			{local, `{"host":"elsewhere"}`},
			{peer, `{"from":{"host":"peer","id":"peer/a1"}}`},
		} {
			_, err := routes[method].call(s, test.ctx, json.RawMessage(test.params))
			var denied *api.Error
			if !errors.As(err, &denied) || denied.Code != api.CodeAgentCaller {
				t.Errorf("%s %s: %v", method, test.params, err)
			}
		}
	}
}

func TestConfigIsLocalEvenForPairedClients(t *testing.T) {
	ctx := context.WithValue(t.Context(), connectionKey{}, 1)
	for _, method := range []string{api.MethodConfigShow, api.MethodConfigValidate, api.MethodConfigReload, api.MethodConfigTypes, api.MethodMeshStatus} {
		_, err := routes[method].call(&Server{}, ctx, nil)
		var denied *api.Error
		if !errors.As(err, &denied) || denied.Code != api.CodeForbidden {
			t.Errorf("%s: %v", method, err)
		}
	}
}

func TestACallForAHostThisDaemonDoesNotLinkIsRefused(t *testing.T) {
	s := &Server{deps: Deps{Self: "mbp"}}
	params, _ := json.Marshal(api.RepoListParams{Host: "elsewhere"})
	_, err := routes[api.MethodRepoList].call(s, context.Background(), params)
	var rpcErr *api.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnknownHost {
		t.Fatalf("err=%v", err)
	}
	for _, own := range []string{"", "local", "mbp"} {
		if peer, err := s.resolve(host.Name(own)); peer != "" || err != nil {
			t.Errorf("%q: peer=%q err=%v", own, peer, err)
		}
	}
}

func TestAnAddressOfThisHostStaysWhole(t *testing.T) {
	s := &Server{deps: Deps{Self: "mbp"}}
	params := api.ReadParams{Agent: "web/a3"}
	peer, err := atAddress(func(p *api.ReadParams) *string { return &p.Agent })(s, &params)
	if err != nil || peer != "" || params.Agent != "web/a3" {
		t.Fatalf("peer=%q agent=%q err=%v", peer, params.Agent, err)
	}
}

func TestAPeerTooOldForACallIsToldToUpgrade(t *testing.T) {
	old := relay.Connection{Protocol: api.Protocol{Major: 3, Minor: 0}, Caps: []string{api.MethodSessionCreate, api.MethodRepoList}}
	for _, test := range []struct {
		method   string
		required api.Protocol
		refused  bool
	}{
		{api.MethodSessionCreate, api.Protocol{}, false},
		{api.MethodSessionCreate, api.Protocol{Major: 3, Minor: 1}, true},
		{api.MethodWorktreeCreate, api.Protocol{}, true},
	} {
		err := takes("supermicro", old, test.method, test.required)
		var rpcErr *api.Error
		if refused := errors.As(err, &rpcErr) && rpcErr.Code == api.CodeUnsupported; refused != test.refused {
			t.Errorf("%s at %v: err=%v", test.method, test.required, err)
		}
	}
}

func TestADisabledLocalAutomationRunnerCanListPeerJobs(t *testing.T) {
	peer := New(Deps{Self: "buildbox"})
	peer.automations = &automationRunner{engine: automations.New("buildbox", automations.Saved{}, func(automations.Saved) error { return nil }, time.Now())}
	job := automations.Automation{
		Name: "remote-job", Host: "buildbox", Source: automations.Config,
		Schedule: &automations.Schedule{Every: time.Hour},
	}
	if _, err := peer.automations.engine.Configure([]automations.Automation{job}, time.Now()); err != nil {
		t.Fatal(err)
	}
	local := New(Deps{Self: "laptop"})
	var calls []string
	local.peers = fakePeers{"buildbox": {Client: &inProcess{server: peer, sent: &calls}, Protocol: api.Current, Caps: api.Methods}}
	list, err := local.listAutomations(t.Context(), api.AutomationListParams{})
	if err != nil || len(list.Automations) != 1 || list.Automations[0].Name != "remote-job" {
		t.Fatalf("aggregate=%+v err=%v", list, err)
	}
	if want := []string{api.MethodAutomationList + ` {"local":true}`}; !slices.Equal(calls, want) {
		t.Fatalf("peer calls=%q, want %q", calls, want)
	}
	_, err = local.listAutomations(t.Context(), api.AutomationListParams{Local: true})
	var unsupported *api.Error
	if !errors.As(err, &unsupported) || unsupported.Code != api.CodeDisabled {
		t.Fatalf("local list err=%v", err)
	}
}

// fakePeers links hosts by their connections; one with no protocol is down.
type fakePeers map[host.Name]relay.Connection

func (f fakePeers) Known(name host.Name) bool { _, ok := f[name]; return ok }

func (f fakePeers) Peer(name host.Name) (relay.Connection, error) {
	connection := f[name]
	if connection.Protocol == (api.Protocol{}) {
		return relay.Connection{}, fmt.Errorf("%s %w", name, relay.ErrUnreachable)
	}
	return connection, nil
}

func (f fakePeers) Await(_ context.Context, name host.Name) (relay.Connection, error) {
	return f.Peer(name)
}

func (f fakePeers) Merge(list api.SessionList) api.SessionList { return list }

func (f fakePeers) Names() []host.Name { return slices.Sorted(maps.Keys(f)) }

// inProcess is another host's daemon answering in this process: each call
// goes through its routes over JSON, as from a paired host's connection.
type inProcess struct {
	server *Server
	// sent are the calls it took, as "method params".
	sent *[]string
}

func (p inProcess) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	*p.sent = append(*p.sent, method+" "+string(raw))
	peer := context.WithValue(ctx, pairingKindKey{}, api.PairPeer)
	answer, err := routes[method].call(p.server, context.WithValue(peer, connectionKey{}, 1), raw)
	if err != nil {
		return wireError(err)
	}
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}

// fakeLifecycle records what a peer's daemon was asked to create and remove.
type fakeLifecycle struct {
	created []string
	clients []mux.ClientID
}

func (f *fakeLifecycle) Create(_ context.Context, request lifecycle.CreateRequest) (lifecycle.Created, error) {
	f.created = append(f.created, request.Name+" "+request.Dir)
	return lifecycle.Created{ID: "$7", Name: request.Name}, nil
}

func (f *fakeLifecycle) DismissLast(_ snapshot.Session, _ []snapshot.Session, closePane func(context.Context) error) ([]string, error) {
	return nil, closePane(context.Background())
}

func (f *fakeLifecycle) Remove(target snapshot.Session, _ []snapshot.Session, client mux.ClientID) lifecycle.Removed {
	f.clients = append(f.clients, client)
	return lifecycle.Removed{Ref: target.Ref()}
}

func (f *fakeLifecycle) HoldKills(change func() error) error { return change() }

type fakeSnapshots snapshot.Snapshot

func (f fakeSnapshots) Load() (snapshot.Snapshot, error) { return snapshot.Snapshot(f), nil }

// lookingAt is a look, from now on, at a host running these sessions.
func lookingAt(t *testing.T, running ...snapshot.Session) *snapshot.Sighting {
	t.Helper()
	seen, err := snapshot.NewWatcher(fakeSnapshots{All: running}, func() time.Time { return time.Now().Add(time.Hour) }).Look()
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

// linked is this host, mbp, linked to supermicro, whose daemon answers in
// this process at protocol speaks.
func linked(speaks api.Protocol) (*Server, *Server, *fakeLifecycle, *[]string) {
	sent := []string{}
	made := &fakeLifecycle{}
	db := snapshot.Session{Host: host.Local, ID: "$7", ShortID: "s1", Name: "db"}
	peer := &Server{deps: Deps{Self: "supermicro", Lifecycle: made, Snapshots: fakeSnapshots{All: []snapshot.Session{db}}}}
	here := &Server{deps: Deps{Self: "mbp"}, peers: fakePeers{
		"supermicro": {Protocol: speaks, Caps: api.Methods, Client: inProcess{server: peer, sent: &sent}},
		"down":       {},
	}}
	return here, peer, made, &sent
}

// call runs method on s with params, as a client's call would.
//
// CONTRACT: route.call's answer, which the caller asserts to the method's result.
func call[P any](s *Server, method string, params P) (any, error) {
	raw, _ := json.Marshal(params)
	return routes[method].call(s, context.Background(), raw)
}

func TestSettleThroughIsNotForwardedAsAnUnconditionalSettle(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 25})
	params := api.MarkParams{Agent: "supermicro/a1", Action: api.MarkSettle, Through: time.Now()}
	var rpcErr *api.Error
	if _, err := call(here, api.MethodMark, params); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || len(*sent) != 0 {
		t.Fatalf("settle through: sent=%v err=%v", *sent, err)
	}
}

func TestEveryRoutedCallIsRefusedByAPeerTooOldForIt(t *testing.T) {
	here, _, made, sent := linked(api.Protocol{Major: 3, Minor: 0})
	for method, params := range map[string]any{
		api.MethodSessionCreate: api.SessionCreateParams{
			Host: "supermicro",
			Name: "app",
			Dir:  "~/code/app",
		},
		api.MethodSessionRecover: api.RecoverParams{
			Host:    "supermicro",
			Session: "s1",
			Pane:    "%1",
			Run:     "a1",
			Action:  "retry",
		},
		api.MethodSpawn:      api.SpawnParams{Host: "supermicro", Kind: "claude"},
		api.MethodMark:       api.MarkParams{Agent: "supermicro/a1", Action: api.MarkPin},
		api.MethodRepoList:   api.RepoListParams{Host: "supermicro"},
		api.MethodRepoStatus: api.RepoParams{Host: "supermicro", Dir: "~/app"},
		api.MethodRepoTrust: api.RepoTrustParams{
			Host: "supermicro",
			Dir:  "~/app",
			Hash: "h",
		},
		api.MethodWorktreeList:   api.WorktreeListParams{Host: "supermicro"},
		api.MethodWorktreeCreate: api.WorktreeCreateParams{Host: "supermicro", Dir: "~/app"},
		api.MethodWorktreeRemove: api.WorktreeRemoveParams{Host: "supermicro", Worktree: "app/feat"},
		api.MethodWorktreeMerge:  api.WorktreeMergeParams{Host: "supermicro", Worktree: "app/feat"},
		api.MethodWorktreeAdopt:  api.WorktreeAdoptParams{Host: "supermicro", Dir: "~/app"},
		api.MethodWorktreePrune:  api.WorktreePruneParams{Host: "supermicro", Dir: "~/app"},
	} {
		var rpcErr *api.Error
		if _, err := call(here, method, params); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
			t.Errorf("%s: err=%v", method, err)
		}
	}
	if len(*sent) != 0 {
		t.Fatalf("a refused call was sent: %v", *sent)
	}
	if _, err := call(here, api.MethodRepoList, api.RepoListParams{Host: "down"}); !errors.Is(err, relay.ErrUnreachable) {
		t.Errorf("an unreachable host: err=%v", err)
	}
	if _, err := call(here, api.MethodSessionCreate, api.SessionCreateParams{Host: "supermicro", Name: "app"}); err != nil || len(made.created) != 1 {
		t.Errorf("a create without dir was refused: err=%v created=%v", err, made.created)
	}
}

// A forwarded removal reaches the peer without this host's caller or host
// name, and its answer comes back naming the peer.
func TestAForwardedRemovalIsCarriedOutByThePeerAndNamedForIt(t *testing.T) {
	here, _, made, sent := linked(api.Current)
	params := api.SessionRemoveParams{Session: api.SessionRef{Host: "supermicro", ID: "$7"}, Name: "db", Caller: api.Caller{Pane: "%3"}}
	answer, err := call(here, api.MethodSessionRemove, params)
	removed, ok := answer.(api.Removed)
	if err != nil || !ok || removed.Ref != (api.SessionRef{Host: "supermicro", ID: "$7"}) || removed.Failure != "" {
		t.Fatalf("removed=%+v err=%v", answer, err)
	}
	if !slices.Equal(made.clients, []mux.ClientID{mux.NoClient}) {
		t.Fatalf("the peer moved clients %v", made.clients)
	}
	if len(*sent) != 1 || strings.Contains((*sent)[0], "supermicro") || strings.Contains((*sent)[0], "%3") {
		t.Fatalf("sent %v", *sent)
	}
}

func TestAPeersRefusalComesBackAsItsCode(t *testing.T) {
	here, _, _, _ := linked(api.Current)
	var rpcErr *api.Error
	if _, err := call(here, api.MethodWorktreeList, api.WorktreeListParams{Host: "supermicro"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}

// A forwarded call names the agent of this host behind it, and never a
// sender the call itself carried: only the connection says who called.
func TestAForwardedCallNamesOnlyTheAgentOfThisHostBehindIt(t *testing.T) {
	params, _ := json.Marshal(api.WorktreeRemoveParams{Worktree: "app/feat", Force: true})
	sent := withOrigin(params, &api.Sender{ID: "mbp/a3", Kind: "claude", Host: "mbp"})
	var got struct {
		Worktree string      `json:"worktree"`
		From     *api.Sender `json:"from"`
	}
	if err := json.Unmarshal(sent, &got); err != nil || got.Worktree != "app/feat" || got.From == nil || got.From.ID != "mbp/a3" || got.From.Kind != "claude" {
		t.Fatalf("sent %s", sent)
	}
	forged, _ := json.Marshal(api.SpawnParams{Kind: "pi", From: &api.Sender{ID: "mbp/a9", Identity: "mbp/g9"}})
	for _, from := range []*api.Sender{nil, {ID: "mbp/a3", Host: "mbp"}} {
		var spawn api.SpawnParams
		if err := json.Unmarshal(withOrigin(forged, from), &spawn); err != nil || spawn.Kind != "pi" {
			t.Fatalf("spawn=%+v err=%v", spawn, err)
		}
		if from == nil && spawn.From != nil || from != nil && (spawn.From == nil || spawn.From.ID != from.ID) {
			t.Errorf("a call carrying %+v, from %+v, was sent from %+v", "mbp/a9", from, spawn.From)
		}
	}
}

// A 3.2 peer takes a spawn but not a unique one, and lists no agent kinds.
func TestAPeerBefore33RefusesUniqueSpawnsAndAgentKinds(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 2})
	for method, params := range map[string]any{
		api.MethodSpawn: api.SpawnParams{
			Host:   "supermicro",
			Kind:   "pi",
			Name:   "app",
			Unique: true,
		},
		api.MethodAgentKinds: api.AgentKindsParams{Host: "supermicro"},
	} {
		var rpcErr *api.Error
		if _, err := call(here, method, params); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported {
			t.Errorf("%s: err=%v", method, err)
		}
	}
	call(here, api.MethodSpawn, api.SpawnParams{Host: "supermicro", Kind: "pi", Name: "app"})
	if len(*sent) != 1 || !strings.HasPrefix((*sent)[0], api.MethodSpawn) {
		t.Fatalf("sent %v", *sent)
	}
}

// A session made a moment ago is found by its multiplexer id, which names
// it before it has a short id.
func TestASessionIsFoundByItsShortIDOrMultiplexerID(t *testing.T) {
	_, peer, _, _ := linked(api.Current)
	for address, name := range map[string]string{"s1": "db", "$7": "", "$7 ": "db"} {
		if session, err := peer.own(strings.TrimSpace(address), name); err != nil || session.ID != "$7" {
			t.Errorf("%q %q: session=%+v err=%v", address, name, session, err)
		}
	}
	var rpcErr *api.Error
	if _, err := peer.own("s1", "renamed"); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeRenamed {
		t.Errorf("a renamed session: err=%v", err)
	}
}

// settingValues answers init.lua settings with already decoded values.
type settingValues map[string]hook.Value

func (s settingValues) Setting(name string) (hook.Value, bool) {
	value, ok := s[name]
	return value, ok
}

// A 3.3 peer answers with its own agents and default, and makes a unique
// session name among its own sessions.
func TestAPeerAnswersWithItsOwnAgentsAndNames(t *testing.T) {
	here, peer, _, _ := linked(api.Current)
	backend := muxtest.New(muxtest.Session("$1", "app"))
	peer.deps.Spawner = &spawn.Spawner{
		Backend: backend, Programs: kinds.All(), Agents: agents.NewTracker(kinds.All(), nil, 0, time.Now),
		Names: lifecycle.NewNames(backend), Settings: settingValues{
			"default_agent": agents.Kind("pi"),
			"agents":        map[agents.Kind]spawn.AgentConfig{"pi": {Tuning: agents.Tuning{Model: "anthropic/opus"}}},
		},
		Find: func(name string) (string, error) {
			if name == "claude" {
				return "/bin/claude", nil
			}
			return "", errors.New("not found")
		},
	}
	answer, err := call(here, api.MethodAgentKinds, api.AgentKindsParams{Host: "supermicro"})
	kinds, ok := answer.(api.AgentKinds)
	if err != nil || !ok || kinds.Default != "pi" || !slices.Equal(kinds.Installed, []string{"claude", "pi"}) || len(kinds.Options) != 2 {
		t.Fatalf("kinds=%+v err=%v", answer, err)
	}
	if pi := kinds.Options[1]; pi.Model != "anthropic/opus" || !slices.Contains(pi.Efforts, "max") {
		t.Fatalf("pi's options=%+v", pi)
	}
	answer, err = call(here, api.MethodSpawn, api.SpawnParams{Host: "supermicro", Kind: "claude", Name: "app", Dir: "~", Unique: true})
	if spawned, ok := answer.(api.Spawned); err != nil || !ok || spawned.SessionName != "app-2" || spawned.Agent != "supermicro/a1" {
		t.Fatalf("spawned=%+v err=%v", answer, err)
	}
}

// A preview is read on the session's own host, which a peer before 3.4
// cannot do.
func TestAPreviewIsReadOnTheSessionsHost(t *testing.T) {
	old, _, _, oldSent := linked(api.Protocol{Major: 3, Minor: 3})
	var rpcErr *api.Error
	if _, err := call(old, api.MethodSessionPreview, api.SessionPreviewParams{Host: "supermicro", Session: "s1"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || len(*oldSent) != 0 {
		t.Fatalf("a 3.3 peer: err=%v sent=%v", err, *oldSent)
	}
	before, _, _, beforeSent := linked(api.Protocol{Major: 3, Minor: 36})
	if _, err := call(before, api.MethodSessionPreview, api.SessionPreviewParams{Host: "supermicro", Session: "s1", Pane: "%2"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnsupported || len(*beforeSent) != 0 {
		t.Fatalf("a 3.36 peer would show its active pane instead: err=%v sent=%v", err, *beforeSent)
	}
	here, peer, _, sent := linked(api.Current)
	backend := muxtest.New(muxtest.Session("$7", "db"))
	backend.SetScreen("%$7", "db> ", 4, 0)
	peer.deps.Backend = backend
	answer, err := call(here, api.MethodSessionPreview, api.SessionPreviewParams{Host: "supermicro", Session: "s1"})
	if preview, ok := answer.(api.SessionPreview); err != nil || !ok || preview.Screen != "db> " || preview.Pane != "%$7" {
		t.Fatalf("preview=%+v err=%v", answer, err)
	}
	if len(*sent) != 1 || strings.Contains((*sent)[0], "supermicro") {
		t.Fatalf("sent %v", *sent)
	}
}

// A selector naming another host's agents as this host shows them reaches
// that host with the names it uses for its own agents.
func TestAForwardedStoppedListSelectsWithThePeersOwnNames(t *testing.T) {
	here, peer, _, sent := linked(api.Current)
	peer.continuity = peer.newContinuity()
	selector := api.Selector{Agents: []string{"supermicro/g1", "mbp/g2"}, Initiator: "supermicro/g4", Labels: map[string]string{"job": "x"}}
	if _, err := call(here, api.MethodStopped, api.StoppedParams{Host: "supermicro", Select: &selector}); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 {
		t.Fatalf("sent %v", *sent)
	}
	var forwarded api.StoppedParams
	if err := json.Unmarshal([]byte(strings.TrimPrefix((*sent)[0], api.MethodStopped+" ")), &forwarded); err != nil {
		t.Fatal(err)
	}
	want := api.Selector{Agents: []string{"g1", "mbp/g2"}, Initiator: "g4", Labels: map[string]string{"job": "x"}}
	if forwarded.Select == nil || !reflect.DeepEqual(*forwarded.Select, want) {
		t.Fatalf("forwarded %+v, want %+v", forwarded.Select, want)
	}
}
