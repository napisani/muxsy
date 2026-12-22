package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// A resumed run that is gone before it reports its conversation leaves the
// agent stopped, and it can be resumed again.
func TestAResumeThatEndsBeforeItsReportLeavesTheAgentStopped(t *testing.T) {
	dir := t.TempDir()
	backend := forkBackend(dir)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","dir":%q`, dir)))
	client := dial(t, paths)
	ctx := context.Background()
	if err := backend.KillSession(ctx, "$1"); err != nil {
		t.Fatal(err)
	}
	identity := stoppedOnce(t, client, "g1").ID
	resumed, err := client.Resume(ctx, api.ResumeParams{Agent: identity})
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.KillSession(ctx, mux.SessionID(resumed.Session)); err != nil {
		t.Fatal(err)
	}
	stoppedOnce(t, client, identity)
	if _, err := client.Resume(ctx, api.ResumeParams{Agent: identity}); err != nil {
		t.Fatalf("the agent did not resume again: %v", err)
	}
}

// A pin set on a run before it reports its conversation stays with the
// agent identity that report names.
func TestAPinBeforeTheFirstReportStaysWithTheAgent(t *testing.T) {
	dir := t.TempDir()
	backend := forkBackend(dir)
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	started, err := client.Spawn(ctx, api.SpawnParams{Kind: "claude", In: "alpha", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Call(ctx, api.MethodMark, api.MarkParams{Agent: started.Agent, Action: api.MarkPin}, nil); err != nil {
		t.Fatal(err)
	}
	report(t, paths, fmt.Sprintf(`{"v":1,"agent":"claude","session":"later","pane":%q,"run":%q,"event":"SessionStart","detail":"startup"}`, started.Pane, started.Agent))
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		entry, found, err := db.AgentEntries().Find(ctx, "claude", "later")
		if err != nil {
			t.Fatal(err)
		}
		if found && entry.Pinned {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pin did not reach the agent: %+v found=%t", entry, found)
		}
	}
}

// stoppedOnce is the client's stopped agents once one with id is among them.
func stoppedOnce(t *testing.T, client *apiclient.Client, id string) api.StoppedAgent {
	t.Helper()
	ctx := context.Background()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var list api.SessionList
		if err := client.Call(ctx, api.MethodSessionList, struct{}{}, &list); err != nil {
			t.Fatal(err)
		}
		stopped, err := client.Stopped(ctx, api.StoppedParams{})
		if err != nil {
			t.Fatal(err)
		}
		if index := slices.IndexFunc(stopped.Agents, func(agent api.StoppedAgent) bool { return agent.ID == id }); index >= 0 {
			return stopped.Agents[index]
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is not stopped: %+v", id, stopped.Agents)
		}
	}
}

func TestAStoppedAgentResumesOnItsConversationAndKeepsItsIdentity(t *testing.T) {
	dir := t.TempDir()
	backend := forkBackend(dir)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","dir":%q`, dir)))
	client := dial(t, paths)
	ctx := context.Background()

	var list api.SessionList
	for deadline := time.Now().Add(5 * time.Second); len(list.Agents) == 0 || list.Agents[0].Identity == ""; time.Sleep(20 * time.Millisecond) {
		if err := client.Call(ctx, api.MethodSessionList, struct{}{}, &list); err != nil || time.Now().After(deadline) {
			t.Fatalf("no identity on the run: %+v err=%v", list.Agents, err)
		}
	}
	identity := list.Agents[0].Identity
	if stopped, err := client.Stopped(ctx, api.StoppedParams{}); err != nil || len(stopped.Agents) != 0 {
		t.Fatalf("a running agent is listed as stopped: %+v err=%v", stopped, err)
	}
	created := len(backend.Created)
	if _, err := client.Resume(ctx, api.ResumeParams{Agent: identity}); !errors.As(err, new(*api.Error)) || len(backend.Created) != created || len(backend.Spawned) != 0 {
		t.Fatalf("resumed an agent that runs: %v", err)
	}

	if err := client.Call(ctx, api.MethodMark, api.MarkParams{Agent: "a1", Action: api.MarkPin}, nil); err != nil {
		t.Fatal(err)
	}
	if err := backend.KillSession(ctx, "$1"); err != nil {
		t.Fatal(err)
	}
	stopped := stoppedOnce(t, client, identity)
	if stopped.Kind != "claude" || stopped.Dir != dir || stopped.SessionName != "alpha" || stopped.Seen.IsZero() {
		t.Fatalf("stopped=%+v", stopped)
	}
	results := make(chan error, 2)
	var resumed api.Spawned
	var mu sync.Mutex
	for range 2 {
		go func() {
			started, err := client.Resume(ctx, api.ResumeParams{Agent: identity})
			if err == nil {
				mu.Lock()
				resumed = started
				mu.Unlock()
			}
			results <- err
		}()
	}
	failures := 0
	for range 2 {
		if err := <-results; err != nil {
			failures++
		}
	}
	if failures != 1 || resumed.Agent == "" || resumed.SessionName != "alpha" {
		t.Fatalf("two resumes at once: resumed=%+v failures=%d", resumed, failures)
	}
	if _, err := client.Resume(ctx, api.ResumeParams{Agent: identity}); err == nil {
		t.Fatal("resumed again before the first run reported its conversation")
	}
	made := backend.Created[len(backend.Created)-1]
	if made.Dir != dir || !slices.Equal(made.Command[:3], []string{"claude", "--resume", "s-%$1"}) {
		t.Fatalf("created=%+v", made)
	}

	report(t, paths, fmt.Sprintf(`{"v":1,"agent":"claude","session":"s-%%$1","pane":%q,"run":%q,"event":"SessionStart","detail":"resume"}`, resumed.Pane, resumed.Agent))
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if err := client.Call(ctx, api.MethodSessionList, struct{}{}, &list); err != nil {
			t.Fatal(err)
		}
		index := slices.IndexFunc(list.Agents, func(agent api.Agent) bool { return agent.Pane == resumed.Pane })
		if index >= 0 && list.Agents[index].Identity == identity && list.Agents[index].ID == resumed.Agent && list.Agents[index].Attention.Pinned {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the resumed run is not %s's, pinned: %+v", identity, list.Agents)
		}
	}

	var rpcErr *api.Error
	if _, err := client.Resume(ctx, api.ResumeParams{Agent: "g99"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("an unknown agent: %v", err)
	}
}
