package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

const idleComposer = "────\n❯ \n────\n"

// endedTurn is Claude's screen once a turn has ended without its stop
// reported: the turn's prompt, then its done line, above the composer.
const endedTurn = "❯ earlier\n✻ Worked for 1s · done 10:00 AM\n────\n❯ \n────\n"

// claudeLine is one Claude hook report from pane.
func claudeLine(pane, event, extra string) string {
	return fmt.Sprintf(`{"v":1,"agent":"claude","session":"s-%s","pane":"%s","event":"%s"%s}`, pane, pane, event, extra)
}

// agentBackend is two sessions, each with a Claude at rest whose screen
// shows a paste and empties on Enter, as a real one does.
func agentBackend() *muxtest.Backend {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	for _, pane := range []mux.PaneID{"%$1", "%$2"} {
		backend.SetScreen(pane, idleComposer, 2, 1)
	}
	backend.Hook = func(operation string) {
		verb, pane, _ := strings.Cut(operation, " ")
		switch verb {
		case "paste":
			backend.SetScreen(mux.PaneID(pane), "────\n❯ [Pasted text]\n────\n", 16, 1)
		case "submit":
			backend.SetScreen(mux.PaneID(pane), idleComposer, 2, 1)
		}
	}
	return backend
}

// startsTurns has the Claude in each pane report a turn starting when Enter
// is pressed, p1 first, as a real one's UserPromptSubmit hook does.
func startsTurns(backend *muxtest.Backend, paths apiclient.Paths) {
	screens := backend.Hook
	turns := make(map[string]int)
	backend.Hook = func(operation string) {
		screens(operation)
		if verb, pane, _ := strings.Cut(operation, " "); verb == "submit" {
			turns[pane]++
			_, _ = post(paths, claudeLine(pane, "UserPromptSubmit", fmt.Sprintf(`,"turn":"p%d"`, turns[pane])))
		}
	}
}

// waitFor waits as the CLI does: again with the wait's id while it is
// pending.
func waitFor(t *testing.T, client *apiclient.Client, params api.WaitParams) api.WaitResult {
	t.Helper()
	for {
		result, err := client.Wait(context.Background(), params)
		if err != nil {
			t.Fatal(err)
		}
		if result.Result != api.WaitPending {
			return result
		}
		params = api.WaitParams{WaitID: result.WaitID}
	}
}

func status(t *testing.T, client *apiclient.Client, id string, want delivery.State) api.Send {
	t.Helper()
	var sent api.Send
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var err error
		if sent, err = client.SendStatus(context.Background(), api.SendStatusParams{Send: id}); err == nil && sent.State == string(want) {
			return sent
		}
	}
	t.Fatalf("send %s is %s (%s), want %s", id, sent.State, sent.Reason, want)
	return sent
}

func TestASendIsDeliveredAndItsWaitEndsWithTheTurn(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()

	sent, err := client.Send(ctx, api.SendParams{Agent: "alpha", Text: "run the tests"})
	if err != nil || sent.ID != "m1" || sent.Agent != "a1" {
		t.Fatalf("sent=%+v err=%v", sent, err)
	}
	status(t, client, sent.ID, delivery.Submitted)
	if pasted := backend.Pasted["%$1"]; len(pasted) != 1 || pasted[0] != "run the tests" {
		t.Fatalf("pasted=%q: a person's message carries no envelope", pasted)
	}
	if waited := waitFor(t, client, api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(0.3)}); waited.Result != api.WaitTimedOut {
		t.Fatalf("a wait before the turn ends: %+v", waited)
	}
	done := make(chan api.WaitResult, 1)
	go func() { done <- waitFor(t, client, api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(10)}) }()
	time.Sleep(300 * time.Millisecond)
	report(t, paths, claudeLine("%$1", "Stop", `,"turn":"p1"`))
	if result := <-done; result.Result != api.WaitReached || result.Agent != "a1" {
		t.Fatalf("result=%+v", result)
	}
}

// otherProcess is a process outside the test's own tree.
func otherProcess(t *testing.T) int {
	t.Helper()
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	return other.Process.Pid
}

func TestAnAgentsMessageCarriesAnEnvelopeAndIsAudited(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	deps := daemontest.Deps(t, backend, nil)
	daemontest.Serve(t, paths, deps)
	// The test's own process is agent a1, so its calls are a1's.
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))))
	client := dial(t, paths)
	ctx := context.Background()
	sent, err := client.Send(ctx, api.SendParams{Agent: "a2", Text: "please review"})
	if err != nil || sent.From != "a1" {
		t.Fatalf("sent=%+v err=%v", sent, err)
	}
	status(t, client, sent.ID, delivery.Submitted)
	pasted := backend.Pasted["%$2"]
	if len(pasted) != 1 || !strings.Contains(pasted[0], `Message from agent a1 (claude in session "alpha" on testhost)`) ||
		!strings.Contains(pasted[0], "please review") || !strings.Contains(pasted[0], "muxsy agent send a1 ") {
		t.Fatalf("pasted=%q", pasted)
	}
	if _, err := client.Send(ctx, api.SendParams{Agent: "a1", Text: "me"}); err == nil {
		t.Fatal("an agent sent to itself")
	}
	if _, err := client.Read(ctx, api.ReadParams{Agent: "a2"}); err != nil {
		t.Fatal(err)
	}
	// Only a paired host may name a sender, and a person's actions are not
	// an agent's.
	report(t, paths, claudeLine("%$1", "SessionEnd", ""))
	forged := &api.Sender{ID: "a9", Kind: "pi"}
	if sent, err := client.Send(ctx, api.SendParams{Agent: "a2", Text: "plain", From: forged}); err != nil || sent.From != "" {
		t.Fatalf("a forged sender: %+v %v", sent, err)
	}
	if _, err := client.Read(ctx, api.ReadParams{Agent: "a2"}); err != nil {
		t.Fatal(err)
	}
	entries, err := client.AuditQuery(ctx, api.AuditFilter{})
	if err != nil || len(entries) != 3 {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if entry := entries[0]; entry.Agent != "a1" || entry.Kind != "claude" || entry.Action != api.MethodSend || entry.Target != "a2" ||
		!strings.Contains(entry.Detail, "m1: please review") {
		t.Fatalf("send entry=%+v", entry)
	}
	if entry := entries[1]; entry.Error == "" || entries[2].Action != api.MethodRead {
		t.Fatalf("entries=%+v", entries)
	}
}

func TestAMessageOutlivesTheAgentItNeverReached(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	deps := daemontest.Deps(t, agentBackend(), nil)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	if _, err := client.Queue(ctx, api.QueueParams{Agent: "a9"}); err == nil {
		t.Fatal("an agent nobody knows has a queue")
	}
	sent, err := deps.Deliverer.Enqueue(delivery.Send{Agent: "a9", Pane: "%$9", Text: "too late"})
	if err != nil {
		t.Fatal(err)
	}
	status(t, client, sent.ID, delivery.Dropped)
	queue, err := client.Queue(ctx, api.QueueParams{Agent: "a9"})
	if err != nil || len(queue.Sends) != 1 || queue.Sends[0].Message != "too late" {
		t.Fatalf("queue=%+v err=%v", queue, err)
	}
}

func TestOnlyAPersonRemovesAQueuedMessage(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))),
		claudeLine("%$2", "UserPromptSubmit", `,"turn":"p1"`))
	client := dial(t, paths)
	ctx := context.Background()
	sent, err := client.Send(ctx, api.SendParams{Agent: "a2", Text: "review", Via: "Not an agent's to say"})
	if err != nil {
		t.Fatal(err)
	}
	queue, err := client.Queue(ctx, api.QueueParams{Agent: "a2"})
	if err != nil || len(queue.Sends) != 1 || queue.Sends[0].Message != "review" || queue.Sends[0].From != "a1" || queue.Sends[0].Via != "" {
		t.Fatalf("queue=%+v err=%v", queue, err)
	}
	var refused *api.Error
	if _, err := client.Unsend(ctx, api.UnsendParams{Send: sent.ID}); !errors.As(err, &refused) || refused.Code != api.CodeAgentCaller {
		t.Fatalf("an agent removed a message: %v", err)
	}
	report(t, paths, claudeLine("%$1", "SessionEnd", ""))
	if removed, err := client.Unsend(ctx, api.UnsendParams{Send: sent.ID}); err != nil || removed.State != api.SendRemoved {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	if waited := waitFor(t, client, api.WaitParams{Send: sent.ID}); waited.Result != api.WaitExited || waited.State != api.SendRemoved {
		t.Fatalf("a wait on a removed message: %+v", waited)
	}
	if queue, err := client.Queue(ctx, api.QueueParams{Agent: "a2"}); err != nil || len(queue.Sends) != 0 {
		t.Fatalf("queue=%+v err=%v", queue, err)
	}
}

// An agent's worktree call is recorded with the worktree, its host and its
// risks, even when refused.
func TestAnAgentsWorktreeCallIsAuditedWithWhatItActsOn(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())))
	client := dial(t, paths)
	ctx := context.Background()
	if _, err := client.WorktreeRemove(ctx, api.WorktreeRemoveParams{Host: "elsewhere", Worktree: "app/feat", Force: true, Line: "delete"}); err == nil {
		t.Fatal("a host not in the list took the call")
	}
	entries, err := client.AuditQuery(ctx, api.AuditFilter{})
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if entry := entries[0]; entry.Agent != "a1" || entry.Action != api.MethodWorktreeRemove || entry.Target != "app/feat" ||
		entry.Detail != "on elsewhere force line delete" || entry.Error == "" {
		t.Fatalf("entry=%+v", entry)
	}
}

func TestAWaitAnswersNeedsInputWhenTheTurnAsksSomething(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()
	sent, _ := client.Send(ctx, api.SendParams{Agent: "a1", Text: "delete the branch"})
	status(t, client, sent.ID, delivery.Submitted)
	report(t, paths, claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	if result := waitFor(t, client, api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(5)}); result.Result != api.WaitNeedsInput {
		t.Fatalf("result=%+v", result)
	}
	report(t, paths, claudeLine("%$1", "SessionEnd", ""))
	if result := waitFor(t, client, api.WaitParams{Agent: "a1", Turn: "p1", TimeoutSeconds: seconds(5)}); result.Result != api.WaitExited {
		t.Fatalf("result=%+v", result)
	}
}

func TestReadShowsTheScreenOrTheLastReply(t *testing.T) {
	backend := agentBackend()
	backend.SetScreen("%$1", "⏺ Done.\n"+idleComposer, 2, 2)
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"All tests pass."}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+transcript+`"`))
	client := dial(t, paths)
	ctx := context.Background()
	if read, err := client.Read(ctx, api.ReadParams{Agent: "alpha"}); err != nil || !strings.HasPrefix(read.Screen, "⏺ Done.") {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	if read, err := client.Read(ctx, api.ReadParams{Agent: "a1", LastReply: true}); err != nil || read.Reply != "All tests pass." {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	if _, err := client.Read(ctx, api.ReadParams{Agent: "beta"}); !errors.Is(err, api.ErrNoAgent) {
		t.Fatalf("a session without an agent: %v", err)
	}
}

func TestAWaitOutlivesARestartAndKeepsItsDeadline(t *testing.T) {
	t.Parallel()
	backend := agentBackend()
	stored := sqlitetest.Open(t)
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	run := func() (*apiclient.Client, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- daemon.Run(ctx, paths, daemontest.Build(daemontest.DepsFrom(backend, nil, stored))) }()
		client := dialWhenUp(t, paths)
		return client, func() { _ = client.Close(); cancel(); <-done }
	}
	client, stop := run()
	// A busy agent holds the send, so the waits on it keep running.
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`))
	sent, err := client.Send(context.Background(), api.SendParams{Agent: "a1", Text: "after this turn"})
	if err != nil {
		t.Fatal(err)
	}
	short, err := client.Wait(context.Background(), api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(1)})
	if err != nil || short.Result != api.WaitPending || short.WaitID == "" {
		t.Fatalf("a new wait answers at once with its id: %+v %v", short, err)
	}
	long, _ := client.Wait(context.Background(), api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(60)})
	stop()
	backend.SetScreen("%$1", endedTurn, 2, 3)
	time.Sleep(1100 * time.Millisecond)

	client, stop = run()
	defer stop()
	if result := waitFor(t, client, api.WaitParams{WaitID: short.WaitID}); result.Result != api.WaitTimedOut {
		t.Fatalf("the short wait's deadline passed while the daemon was down: %+v", result)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := client.Wait(ctx, api.WaitParams{WaitID: long.WaitID}); err == nil || ctx.Err() == nil {
		t.Fatalf("the long wait did not resume: %v", err)
	}
	// Queued afresh, the send goes once the restored agent's screen, which
	// shows its turn ended, settles it.
	status(t, client, sent.ID, delivery.Submitted)
}

func dialWhenUp(t *testing.T, paths apiclient.Paths) *apiclient.Client {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if client, err := apiclient.Dial(context.Background(), paths.Socket()); err == nil {
			return client
		}
	}
	t.Fatal("the daemon did not listen")
	return nil
}

func TestADecidedWaitGivesItsAnswerAgain(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()
	sent, _ := client.Send(ctx, api.SendParams{Agent: "a1", Text: "go"})
	status(t, client, sent.ID, delivery.Submitted)
	first, _ := client.Wait(ctx, api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(10)})
	report(t, paths, claudeLine("%$1", "Stop", `,"turn":"p1"`))
	if result := waitFor(t, client, api.WaitParams{WaitID: first.WaitID}); result.Result != api.WaitReached {
		t.Fatalf("result=%+v", result)
	}
	// The answer above may never have reached its caller.
	if again := waitFor(t, client, api.WaitParams{WaitID: first.WaitID}); again.Result != api.WaitReached || again.WaitID != first.WaitID {
		t.Fatalf("again=%+v", again)
	}
}

func TestAWaitOnAnIndeterminateSendHasNoAnswer(t *testing.T) {
	backend := agentBackend()
	stored := sqlitetest.Open(t)
	// A daemon that died mid-paste left this send submitting.
	now := time.Now()
	err := stored.Deliveries().Save(context.Background(), delivery.Ledger{Next: 1, Sends: map[string]delivery.Send{
		"m1": {ID: "m1", Agent: "a1", Pane: "%$1", Kind: claude.Kind, Text: "go", State: delivery.Submitting, Created: now, Updated: now},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.DepsFrom(backend, nil, stored))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"p9"`), claudeLine("%$1", "Stop", `,"turn":"p9"`))
	client := dial(t, paths)
	if result, err := client.Wait(context.Background(), api.WaitParams{Send: "m1"}); !errors.Is(err, api.ErrIndeterminate) {
		t.Fatalf("a later turn answered an indeterminate send: %+v %v", result, err)
	}
}

func TestADeliveryStepSavesTheAgentsCountsWithIt(t *testing.T) {
	db := sqlitetest.Open(t)
	tracked := agents.NewTracker(kinds.All(), nil, 0, time.Now)
	tracked.Observe(agents.Event{V: agents.EventVersion, Agent: claude.Kind, Session: "s", Pane: "%1", Event: "SessionStart", Detail: "startup"})
	tracked.Observe(agents.Event{V: agents.EventVersion, Agent: claude.Kind, Session: "s", Pane: "%1", Event: "UserPromptSubmit", Turn: "p1"})
	ctx := context.Background()
	book, err := daemon.NewStoreBook(ctx, db.Deliveries(), tracked)
	if err != nil {
		t.Fatal(err)
	}
	if err := book.Update(func(ledger *delivery.Ledger) error { ledger.Next++; return nil }); err != nil {
		t.Fatal(err)
	}
	savedAgents, err := db.Agents().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := db.Deliveries().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved := savedAgents.Agents["a1"]
	if saved.Starts != 1 || ledger.Next != 1 {
		t.Fatalf("saved=%+v", saved)
	}
	if _, changed := tracked.Unsaved(); changed {
		t.Fatal("the tracker still has unsaved changes")
	}
}

func seconds(value float64) *float64 { return &value }

func TestAWaitWithNoTimeoutSaysWhereTheSendStands(t *testing.T) {
	backend := agentBackend()
	backend.SetScreen("%$1", "────\n❯ half typed\n────\n", 12, 1)
	paths := daemontest.ShortPaths(t)
	startsTurns(backend, paths)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	sent, _ := client.Send(context.Background(), api.SendParams{Agent: "a1", Text: "go"})
	status(t, client, sent.ID, delivery.Held)
	result, err := client.Wait(context.Background(), api.WaitParams{Send: sent.ID, TimeoutSeconds: seconds(0)})
	if err != nil || result.Result != api.WaitTimedOut || result.State != string(delivery.Held) || result.Reason != "a draft is in the composer" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestTheLastReplyIsTheOneTheTurnEndedWithBeforeTheSessionFileHasIt(t *testing.T) {
	backend := agentBackend()
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Older."}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+transcript+`"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`),
		claudeLine("%$1", "Stop", `,"turn":"p1","reply":"Newest."`))
	read, err := dial(t, paths).Read(context.Background(), api.ReadParams{Agent: "a1", LastReply: true})
	if err != nil || read.Reply != "Newest." {
		t.Fatalf("read=%+v err=%v", read, err)
	}
}
