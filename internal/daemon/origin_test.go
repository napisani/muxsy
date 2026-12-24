package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// labeled spawns a claude agent with labels and has it report conversation,
// returning what started once the run has its identity.
func labeled(t *testing.T, client *apiclient.Client, paths apiclient.Paths, dir, conversation string, labels map[string]string) (api.Spawned, api.Agent) {
	t.Helper()
	ctx := context.Background()
	started, err := client.Spawn(ctx, api.SpawnParams{Kind: "claude", Name: conversation, Dir: dir, Labels: labels})
	if err != nil {
		t.Fatal(err)
	}
	report(t, paths, fmt.Sprintf(`{"v":1,"agent":"claude","session":%q,"pane":%q,"run":%q,"event":"SessionStart","detail":"startup","dir":%q}`,
		conversation, started.Pane, started.Agent, dir))
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var list api.SessionList
		if err := client.Call(ctx, api.MethodSessionList, struct{}{}, &list); err != nil {
			t.Fatal(err)
		}
		for _, agent := range list.Agents {
			if agent.ID == started.Agent && agent.Identity != "" {
				return started, agent
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s has no identity: %+v", started.Agent, list.Agents)
		}
	}
}

func originServer(t *testing.T) (*muxtest.Backend, apiclient.Paths, *apiclient.Client, string) {
	t.Helper()
	dir := t.TempDir()
	backend := forkBackend(dir)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.DepsFrom(backend, nil, sqlitetest.Open(t)))
	return backend, paths, dial(t, paths), dir
}

// A person's spawn records them as the initiator, and the labels it names
// stay with the agent's identity once it stops.
func TestASpawnsLabelsAndInitiatorStayWithItsAgent(t *testing.T) {
	backend, paths, client, dir := originServer(t)
	ctx := context.Background()
	started, agent := labeled(t, client, paths, dir, "work", map[string]string{"job": "explore-7"})
	if agent.Labels["job"] != "explore-7" || agent.Initiator == nil || agent.Initiator.Kind != api.InitiatorPerson {
		t.Fatalf("listed agent=%+v initiator=%+v", agent, agent.Initiator)
	}
	if err := backend.KillSession(ctx, mux.SessionID(started.Session)); err != nil {
		t.Fatal(err)
	}
	stopped := stoppedOnce(t, client, agent.Identity)
	if stopped.Labels["job"] != "explore-7" || stopped.Initiator == nil || stopped.Initiator.Kind != api.InitiatorPerson {
		t.Fatalf("stopped=%+v", stopped)
	}
	var refused *api.Error
	if _, err := client.Spawn(ctx, api.SpawnParams{Kind: "claude", Name: "bad", Dir: dir, Labels: map[string]string{"Bad Key": "x"}}); !errors.As(err, &refused) ||
		refused.Code != api.CodeInvalidParams {
		t.Fatalf("a bad label was taken: %v", err)
	}
}

// agent.stopped with a selector lists only the stopped agents it names, and
// refuses one that names nothing.
func TestTheStoppedListKeepsOnlyTheAgentsASelectorNames(t *testing.T) {
	backend, paths, client, dir := originServer(t)
	ctx := context.Background()
	explore, first := labeled(t, client, paths, dir, "one", map[string]string{"job": "explore"})
	review, second := labeled(t, client, paths, dir, "two", map[string]string{"job": "review"})
	for _, started := range []api.Spawned{explore, review} {
		if err := backend.KillSession(ctx, mux.SessionID(started.Session)); err != nil {
			t.Fatal(err)
		}
	}
	stoppedOnce(t, client, first.Identity)
	stoppedOnce(t, client, second.Identity)
	got, err := client.Stopped(ctx, api.StoppedParams{Select: &api.Selector{Labels: map[string]string{"job": "explore"}}})
	if err != nil || len(got.Agents) != 1 || got.Agents[0].ID != first.Identity {
		t.Fatalf("stopped job=explore: %+v err=%v", got.Agents, err)
	}
	if _, err := client.Stopped(ctx, api.StoppedParams{Select: &api.Selector{}}); err == nil {
		t.Fatal("an empty selector was taken")
	}
}

// A send to an identity reaches its running agent; once it stops, the send
// is refused unless it wakes the agent, which resumes with the message.
func TestASendToAnIdentityReachesItsRunAndWakesItOnlyWhenAsked(t *testing.T) {
	backend, paths, client, dir := originServer(t)
	ctx := context.Background()
	started, agent := labeled(t, client, paths, dir, "work", map[string]string{"job": "x"})
	sent, err := client.Send(ctx, api.SendParams{Agent: agent.Identity, Text: "keep going"})
	if err != nil || sent.Agent != started.Agent {
		t.Fatalf("send to the live identity: %+v err=%v", sent, err)
	}
	if err := backend.KillSession(ctx, mux.SessionID(started.Session)); err != nil {
		t.Fatal(err)
	}
	stoppedOnce(t, client, agent.Identity)
	created := len(backend.Created) + len(backend.Spawned)
	var refused *api.Error
	if _, err := client.Send(ctx, api.SendParams{Agent: agent.Identity, Text: "come back"}); !errors.As(err, &refused) ||
		refused.Code != api.CodeInvalidParams || len(backend.Created)+len(backend.Spawned) != created {
		t.Fatalf("a send without wake to a stopped agent: %v", err)
	}
	woken, err := client.Send(ctx, api.SendParams{Agent: agent.Identity, Text: "come back", Wake: true})
	if err != nil || woken.ID == "" || woken.Agent == started.Agent || woken.Text != "come back" {
		t.Fatalf("wake: %+v err=%v", woken, err)
	}
	if len(backend.Created)+len(backend.Spawned) != created+1 {
		t.Fatalf("waking started %d agents", len(backend.Created)+len(backend.Spawned)-created)
	}
	if _, err := client.Send(ctx, api.SendParams{Agent: agent.Identity, Text: "again", Wake: true}); err != nil {
		t.Fatalf("a second wake while the first is starting: %v", err)
	}
	if len(backend.Created)+len(backend.Spawned) != created+1 {
		t.Fatal("a second wake started another agent on the same conversation")
	}
}

// A launch that reports before muxsy has remembered it still gives its
// identity the initiator and labels it was started with, even if it never
// reports again.
func TestALaunchReportingBeforeItIsRememberedKeepsItsOrigin(t *testing.T) {
	dir := t.TempDir()
	backend := forkBackend(dir)
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	run := deps.Agents.Reserve()
	lead := agents.Initiator{Kind: agents.ByAgent, ID: "g9"}
	deps.Agents.Expect(run, lead, agents.Labels{"job": "x"})
	report(t, paths, claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"run":%q,"detail":"startup","dir":%q`, run, dir)))
	ctx := context.Background()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		entry, found, err := db.AgentEntries().Find(ctx, "claude", "s-%$1")
		if err != nil {
			t.Fatal(err)
		}
		if found && entry.Initiator == lead && entry.Labels["job"] == "x" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the identity lost its launch's origin: %+v found=%t", entry, found)
		}
	}
}
