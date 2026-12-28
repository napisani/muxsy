package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/devin"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

const permission = "Do you want to run it?\n❯ 1. Yes\n  2. No\n"

// pressed are the keys and text the backend was given, in order.
func pressed(operations []string) []string {
	var input []string
	for _, operation := range operations {
		if strings.HasPrefix(operation, "keys ") || strings.HasPrefix(operation, "type ") {
			input = append(input, operation)
		}
	}
	return input
}

func TestAnInputAnswersAWaitingAgentOnTheScreenTheCallerSaw(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	ctx := context.Background()

	read, err := client.Read(ctx, api.ReadParams{Agent: "a1"})
	if err != nil || read.ScreenHash == "" {
		t.Fatalf("read=%+v err=%v", read, err)
	}
	if _, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{"Enter"}}); !errors.Is(err, api.ErrNotWaiting) {
		t.Fatalf("an input to an agent at rest: %v", err)
	}

	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$1", permission, 1, 1)
	backend.Hook = func(operation string) {
		if operation == "keys %$1 Down" {
			backend.SetScreen("%$1", "Do you want to run it?\n  1. Yes\n❯ 2. No\n", 1, 2)
		}
	}
	if _, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{"Down"}}); !errors.Is(err, api.ErrScreenChanged) {
		t.Fatalf("an input on a screen the caller never saw: %v", err)
	} else if now, ok := api.ScreenNow(err); !ok || now.ScreenHash != mux.ParseView(permission, 1, 1).Hash() || !strings.Contains(now.Screen, "1. Yes") {
		t.Fatalf("the refusal's screen: %+v", now)
	}
	if input := pressed(backend.Operations); len(input) != 0 {
		t.Fatalf("pressed %q on a changed screen", input)
	}

	seen, err := client.Read(ctx, api.ReadParams{Agent: "a1", Colors: true})
	if err != nil || !strings.Contains(seen.Screen, "1. Yes") {
		t.Fatalf("read=%+v err=%v", seen, err)
	}
	moved, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: seen.ScreenHash, Keys: []string{"Down"}})
	if err != nil || !moved.Changed || !strings.Contains(moved.Screen, "❯ 2. No") || moved.State != api.AgentAwaitingApproval {
		t.Fatalf("moved=%+v err=%v", moved, err)
	}
	// Named keys go together, and a character is typed as it is.
	if _, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: moved.ScreenHash, Keys: []string{"Up", "Up", ";", "Enter"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: moved.ScreenHash, Text: "é 界 😀"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"keys %$1 Down", "keys %$1 Up Up", "type %$1 ;", "keys %$1 Enter", "type %$1 é 界 😀"}
	if input := pressed(backend.Operations); !slices.Equal(input, want) {
		t.Fatalf("pressed %q, want %q", input, want)
	}

	entries, err := client.AuditQuery(ctx, api.AuditFilter{Action: api.MethodInput})
	if err != nil || len(entries) != 5 {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if entry := entries[1]; entry.Detail != "keys Down" || !strings.Contains(entry.Error, "screen changed") {
		t.Fatalf("a refused input: %+v", entry)
	}
	if entry := entries[2]; entry.Agent != "" || entry.Target != "a1" || entry.Detail != "keys Down" || entry.Error != "" {
		t.Fatalf("a person's input: %+v", entry)
	}
	// Characters typed may be a secret: the log keeps only how many.
	if entries[3].Detail != "keys Up Up * Enter (the screen did not change)" || entries[4].Detail != "text of 5 characters (the screen did not change)" {
		t.Fatalf("what the log keeps of typing: %q, %q", entries[3].Detail, entries[4].Detail)
	}
}

// A key the agent ignores answers nothing, though its screen looks busy.
func TestAnInputThatChangesNothingLeavesAScreenFollowedAgentAsking(t *testing.T) {
	backend := agentBackend()
	const busy = "┃ deploy it\nThinking · 2s (esc twice to interrupt)\n"
	backend.SetScreen("%$1", busy, 0, 0)
	// Such an agent is its pane's process, which must be no ancestor of this
	// caller's.
	backend.Processes = map[mux.PaneID]int{"%$1": 1 << 30}
	paths := daemontest.ShortPaths(t)
	deps := daemontest.Deps(t, backend, nil)
	deps.Agents = agents.NewTracker(deps.AgentPrograms, map[string]agents.Agent{"a1": {
		Kind: devin.CloudKind, Pane: "%$1", State: agents.Blocked, Unblocked: agents.Working,
		Turns: []string{"t1"}, ScreenHash: mux.ParseView(busy, 0, 0).Hash(),
	}}, 1, time.Now)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	input := func(key string) api.InputResult {
		t.Helper()
		read, err := client.Read(ctx, api.ReadParams{Agent: "a1"})
		if err != nil {
			t.Fatal(err)
		}
		result, err := client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{key}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if ignored := input("Down"); ignored.Changed || ignored.State != api.AgentBlocked {
		t.Fatalf("after a key it ignored: %+v", ignored)
	}
	backend.Hook = func(operation string) {
		if operation == "keys %$1 Enter" {
			backend.SetScreen("%$1", strings.Replace(busy, "2s", "3s", 1), 0, 0)
		}
	}
	if answered := input("Enter"); !answered.Changed || answered.State != api.AgentWorking {
		t.Fatalf("after its answer: %+v", answered)
	}
}

// heldKeys holds the first write until released, and says when a screen
// is read.
type heldKeys struct {
	*muxtest.Backend
	pressing, release, looked chan struct{}
	held                      bool
}

func (b *heldKeys) WriteIfShown(ctx context.Context, pane mux.PaneID, seen mux.View, inputs []mux.Input) (bool, error) {
	if !b.held {
		b.held = true
		close(b.pressing)
		<-b.release
	}
	return b.Backend.WriteIfShown(ctx, pane, seen, inputs)
}

func (b *heldKeys) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	select {
	case b.looked <- struct{}{}:
	default:
	}
	return b.Backend.View(ctx, pane)
}

// movesAfterLook changes the pane once, right after the next screen read,
// as an agent's dialog does when it closes on its own.
type movesAfterLook struct {
	*muxtest.Backend
	mu   sync.Mutex
	then func()
}

func (b *movesAfterLook) View(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	view, err := b.Backend.View(ctx, pane)
	b.mu.Lock()
	then := b.then
	b.then = nil
	b.mu.Unlock()
	if then != nil {
		then()
	}
	return view, err
}

// A dialog that changes after the daemon checks the screen, before the
// keys, takes no keys: the multiplexer types only onto the screen checked.
func TestKeysAreHeldWhenTheDialogMovesAfterTheCheck(t *testing.T) {
	backend := agentBackend()
	moving := &movesAfterLook{Backend: backend}
	deps := daemontest.Deps(t, backend, nil)
	deps.Backend = moving
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$1", permission, 1, 1)
	client := dial(t, paths)
	ctx := context.Background()
	read, err := client.Read(ctx, api.ReadParams{Agent: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	moving.mu.Lock()
	moving.then = func() { backend.SetScreen("%$1", "Delete every file?\n❯ 1. Yes\n  2. No\n", 1, 1) }
	moving.mu.Unlock()
	_, err = client.Input(ctx, api.InputParams{Agent: "a1", ScreenHash: read.ScreenHash, Keys: []string{"Down", "Enter"}})
	if !errors.Is(err, api.ErrScreenChanged) {
		t.Errorf("an input onto a dialog that moved: %v, want the screen changed", err)
	}
	if input := pressed(backend.Operations); len(input) != 0 {
		t.Fatalf("pressed %q on a dialog the person never saw", input)
	}
}

// Two people answering the screen they both saw: the second checks it only
// after the first's keys, so it finds the screen moved and types nothing.
func TestTwoInputsOnOneScreenAnswerOnce(t *testing.T) {
	backend := agentBackend()
	held := &heldKeys{Backend: backend, pressing: make(chan struct{}), release: make(chan struct{}), looked: make(chan struct{}, 1)}
	deps := daemontest.Deps(t, backend, nil)
	deps.Backend = held
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$1", permission, 1, 1)
	backend.Hook = func(operation string) {
		if operation == "keys %$1 Down" {
			backend.SetScreen("%$1", "Do you want to run it?\n  1. Yes\n❯ 2. No\n", 1, 2)
		}
	}
	ctx := context.Background()
	seen, err := dial(t, paths).Read(ctx, api.ReadParams{Agent: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	answer := func() chan error {
		done := make(chan error, 1)
		go func() {
			_, err := dial(t, paths).Input(ctx, api.InputParams{Agent: "a1", ScreenHash: seen.ScreenHash, Keys: []string{"Down"}})
			done <- err
		}()
		return done
	}
	first := answer()
	<-held.pressing
	for len(held.looked) > 0 {
		<-held.looked
	}
	second := answer()
	select {
	case <-held.looked:
		t.Error("a second input read the screen while the first was typing")
	case <-time.After(200 * time.Millisecond):
	}
	close(held.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, api.ErrScreenChanged) {
		t.Fatalf("the second input: %v, want the screen changed", err)
	}
	if input := pressed(backend.Operations); len(input) != 1 {
		t.Fatalf("pressed %q, want one Down", input)
	}
}

func TestAnInputIsRefusedUnlessItNamesKeysOrText(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`),
		claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	client := dial(t, paths)
	ctx := context.Background()
	for _, params := range []api.InputParams{
		{Agent: "a1", Keys: []string{"Enter"}},
		{Agent: "a1", ScreenHash: "x"},
		{
			Agent:      "a1",
			ScreenHash: "x",
			Keys:       []string{"Enter"},
			Text:       "y",
		},
		{
			Agent:      "a1",
			ScreenHash: "x",
			Keys:       []string{"C-c"},
		},
		{
			Agent:      "a1",
			ScreenHash: "x",
			Keys:       []string{"ab"},
		},
		// A newline would press Enter after the one screen check.
		{
			Agent:      "a1",
			ScreenHash: "x",
			Text:       "staging\n",
		},
		{
			Agent:      "a1",
			ScreenHash: "x",
			Text:       "\x03",
		},
	} {
		var refusal *api.Error
		if _, err := client.Input(ctx, params); !errors.As(err, &refusal) || refusal.Code != api.CodeInvalidParams {
			t.Errorf("%+v: %v", params, err)
		}
	}
}

// An agent may not answer another agent's dialog, which would let an
// orchestrator approve what its workers' settings leave to a person.
func TestAnAgentMayNotAnswerAnotherAgent(t *testing.T) {
	backend := agentBackend()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	// The test's own process is agent a1.
	report(t, paths,
		claudeLine("%$1", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, os.Getpid())),
		claudeLine("%$2", "SessionStart", fmt.Sprintf(`,"detail":"startup","pid":%d`, otherProcess(t))),
		claudeLine("%$2", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$2", "PermissionRequest", `,"tool":"Bash"`))
	backend.SetScreen("%$2", permission, 1, 1)
	client := dial(t, paths)
	_, err := client.Input(context.Background(), api.InputParams{Agent: "a2", ScreenHash: mux.ParseView(permission, 1, 1).Hash(), Keys: []string{"Enter"}})
	if !errors.Is(err, api.ErrAgentCaller) {
		t.Fatalf("err=%v", err)
	}
	if input := pressed(backend.Operations); len(input) != 0 {
		t.Fatalf("an agent pressed %q", input)
	}
}
