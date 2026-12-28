package daemon_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

// post sends adapter reports to the daemon at paths, as an adapter does.
func post(paths apiclient.Paths, lines ...string) (int, error) {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", paths.Socket())
	}}}
	response, err := client.Post("http://muxsy"+api.AgentPath, "application/x-ndjson", strings.NewReader(strings.Join(lines, "\n")+"\n"))
	if err != nil {
		return 0, err
	}
	_ = response.Body.Close()
	return response.StatusCode, nil
}

func report(t *testing.T, paths apiclient.Paths, lines ...string) {
	t.Helper()
	status, err := post(paths, lines...)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusNoContent {
		t.Fatalf("status=%d", status)
	}
}

func TestAgentReportsBecomeStatesAndEvents(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	ctx := context.Background()
	_, subscription, err := dial(t, paths).Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	report(t, paths,
		`{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"SessionStart","detail":"startup"}`,
		`{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"UserPromptSubmit","turn":"p1"}`,
		`{"v":2,"agent":"claude","session":"s1","pane":"%$1","event":"Stop","turn":"p1"}`,
		`not json`,
		`{"v":1,"agent":"vim","session":"s1","pane":"%$1","event":"Stop"}`,
	)
	sawAgents := false
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && !sawAgents; {
		event := next(t, subscription)
		if event.Type == api.EventListChanged && len(event.List.Agents) == 1 && event.List.Agents[0].State == api.AgentWorking {
			sawAgents = true
		}
	}
	if !sawAgents {
		t.Fatal("no event carried the working agent")
	}
	report(t, paths, `{"v":1,"agent":"claude","session":"s1","pane":"%$1","event":"selection","selection":{"model":"sonnet","effort":"medium"}}`)
	for {
		event := next(t, subscription)
		if event.Type != api.EventListChanged || len(event.List.Agents) != 1 || event.List.Agents[0].Model == "" {
			continue
		}
		got := event.List.Agents[0]
		if got.Model != "sonnet" || got.Effort != "medium" || got.SelectionSince.IsZero() || got.State != api.AgentWorking {
			t.Fatalf("agent after switch: %+v", got)
		}
		break
	}
}

func TestAgentsSurviveARestartAsRestoredUntilTheyReport(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	paths := daemontest.ShortPaths(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- daemon.Run(ctx, paths, daemontest.Build(deps)) }()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, err := apiclient.FetchHello(ctx, paths.Socket()); err == nil {
			break
		}
	}
	report(t, paths, `{"v":1,"agent":"codex","session":"c1","pane":"%$1","event":"UserPromptSubmit","turn":"t1","selection":{"model":"test"}}`)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	saved, err := db.Agents().Load(context.Background())
	if err != nil || len(saved.Agents) != 1 {
		t.Fatalf("saved agents=%+v err=%v", saved.Agents, err)
	}

	resumed := daemontest.DepsFrom(backend, nil, db)
	again := daemontest.ShortPaths(t)
	daemontest.Serve(t, again, resumed)
	list, err := dial(t, again).ListSessions(context.Background())
	if err != nil || len(list.Agents) != 1 || !list.Agents[0].Restored || list.Agents[0].Model != "test" {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	report(t, again, `{"v":1,"agent":"codex","session":"c1","pane":"%$1","event":"Stop","turn":"t1"}`)
	list, _ = dial(t, again).ListSessions(context.Background())
	if list.Agents[0].Restored || list.Agents[0].State != api.AgentSettled || list.Agents[0].Outcome != api.OutcomeOK {
		t.Fatalf("after a report=%+v", list.Agents)
	}
}

func TestAnAgentEntryOutlivesItsRun(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	db := sqlitetest.Open(t)
	deps := daemontest.DepsFrom(backend, nil, db)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	entries := db.AgentEntries()
	ctx := t.Context()

	report(t, paths, `{"v":1,"agent":"pi","session":"original","pane":"%$1","event":"session_start","transcript":"/tmp/original.jsonl","dir":"/tmp/project"}`)
	first, ok, err := entries.Find(ctx, pi.Kind, "original")
	if err != nil || !ok || first.Dir != "/tmp/project" || first.Conversation.Transcript != "/tmp/original.jsonl" || first.SessionName != "alpha" || first.Short == "" {
		t.Fatalf("first entry=%+v found=%t err=%v", first, ok, err)
	}
	run, ok := deps.Agents.OnPane("%$1")
	if !ok || run.ID == first.ID {
		t.Fatalf("run=%+v entry=%+v", run, first)
	}

	report(t, paths, `{"v":1,"agent":"pi","session":"other","pane":"%$1","event":"session_start"}`)
	if _, found := deps.Agents.Get(run.ID); found {
		t.Fatal("the old run still exists")
	}
	other, ok, err := entries.Find(ctx, pi.Kind, "other")
	if err != nil || !ok || other.ID == first.ID {
		t.Fatalf("another conversation in the same pane: entry=%+v found=%t err=%v", other, ok, err)
	}
	report(t, paths, `{"v":1,"agent":"pi","session":"original","pane":"%$2","event":"session_start"}`)
	again, ok, err := entries.Find(ctx, pi.Kind, "original")
	if err != nil || !ok || again.ID != first.ID || again.Short != first.Short || again.Conversation != first.Conversation || again.SessionName != "beta" {
		t.Fatalf("resumed entry=%+v found=%t err=%v, want %+v in beta", again, ok, err, first)
	}
	if next, ok := deps.Agents.OnPane("%$2"); !ok || next.ID == run.ID {
		t.Fatalf("resumed conversation did not get a new run: %+v", next)
	}
}

func TestAReportFromOutsideItsPaneIsRefused(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	elsewhere := exec.Command("sleep", "5")
	if err := elsewhere.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = elsewhere.Process.Kill(); _ = elsewhere.Wait() })
	backend.Processes = map[mux.PaneID]int{"%$2": elsewhere.Process.Pid}
	paths := daemontest.ShortPaths(t)
	deps := daemontest.Deps(t, backend, nil)
	daemontest.Serve(t, paths, deps)
	report(t, paths,
		`{"v":1,"agent":"codex","session":"s1","pane":"%$1","event":"SessionStart"}`,
		`{"v":1,"agent":"codex","session":"s2","pane":"%$2","event":"SessionStart"}`,
	)
	list := deps.Agents.Agents()
	if len(list) != 1 || list[0].Pane != "%$1" {
		t.Fatalf("agents=%+v", list)
	}
	if entry, found, err := deps.AgentEntries.Find(t.Context(), "codex", "s2"); err != nil || found {
		t.Fatalf("refused report left an entry: %+v found=%t err=%v", entry, found, err)
	}
}

func TestAnAgentRunByAnotherAgentIsNotThePanes(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	deps := daemontest.Deps(t, backend, nil)
	daemontest.Serve(t, paths, deps)
	inner := exec.Command("sleep", "5")
	if err := inner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inner.Process.Kill(); _ = inner.Wait() })
	report(t, paths,
		fmt.Sprintf(`{"v":1,"agent":"pi","session":"p","pane":"%%$1","pid":%d,"event":"session_start"}`, os.Getpid()),
		fmt.Sprintf(`{"v":1,"agent":"claude","session":"c","pane":"%%$1","pid":%d,"event":"SessionStart","detail":"startup"}`, inner.Process.Pid),
	)
	if list := deps.Agents.Agents(); len(list) != 1 || list[0].Kind != pi.Kind {
		t.Fatalf("agents=%+v", list)
	}
}
