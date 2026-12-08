package daemon_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// twoWindows is session $1 with a shell window and, shown, a window running
// Claude; and $2, whose one window runs a Claude with no session file yet.
func twoWindows() *muxtest.Backend {
	window := func(id mux.WindowID, index int, active bool, pane mux.PaneID) mux.Window {
		return mux.Window{ID: id, Index: index, Active: active, Panes: []mux.Pane{{ID: pane}}}
	}
	alpha := mux.Session{ID: "$1", Name: "alpha", Windows: []mux.Window{window("@1", 0, false, "%1"), window("@2", 1, true, "%2")}}
	backend := muxtest.New(alpha, muxtest.Session("$2", "beta"))
	backend.SetScreen("%1", "$ ls\x1b[31mred\x1b[0m\n", 0, 1)
	backend.SetScreen("%2", "⏺ Done.\n"+idleComposer, 2, 2)
	backend.SetScreen("%$2", idleComposer, 2, 1)
	return backend
}

func TestAPreviewReadsTheShownPaneOrAWindows(t *testing.T) {
	backend := twoWindows()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	ctx := context.Background()

	shown, err := client.PreviewSession(ctx, api.SessionPreviewParams{Session: "$1"})
	if err != nil || shown.Pane != "%2" || shown.Screen != "⏺ Done.\n"+idleComposer {
		t.Fatalf("the shown window: %+v err=%v", shown, err)
	}
	shell, err := client.PreviewSession(ctx, api.SessionPreviewParams{Host: api.LocalHost, Session: "$1", Window: "@1"})
	if err != nil || shell.Pane != "%1" || shell.Screen != "$ ls\x1b[31mred\x1b[0m\n" {
		t.Fatalf("another window: %+v err=%v", shell, err)
	}

	var rpcErr *api.Error
	if _, err := client.PreviewSession(ctx, api.SessionPreviewParams{Session: "$1", Window: "@9"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("another session's window: %v", err)
	}
	if _, err := client.PreviewSession(ctx, api.SessionPreviewParams{Session: "$9"}); !errors.Is(err, api.ErrSessionGone) {
		t.Fatalf("a gone session: %v", err)
	}
	if _, err := client.PreviewSession(ctx, api.SessionPreviewParams{Host: "elsewhere", Session: "$1"}); !errors.Is(err, api.ErrUnknownHost) {
		t.Fatalf("an unknown host: %v", err)
	}
}

// An agent that has not written its session file has no reply yet, which a
// preview shows as such rather than as an error.
func TestAnAgentWithoutASessionFileHasNoReplyYet(t *testing.T) {
	backend := twoWindows()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$2", "SessionStart", `,"detail":"startup"`))
	read, err := dial(t, paths).Read(context.Background(), api.ReadParams{Agent: "a1", LastReply: true})
	if err != nil || read.Reply != "" {
		t.Fatalf("read=%+v err=%v", read, err)
	}
}

func TestASwitchShowsTheWindowItNamesFirst(t *testing.T) {
	backend := twoWindows()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	ctx := context.Background()
	caller := api.Caller{Client: "/dev/ttys009"}

	var rpcErr *api.Error
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$2", Window: "@1", Caller: caller}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("another session's window: %v", err)
	}
	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$1", Window: "@1", Caller: caller}); err != nil {
		t.Fatal(err)
	}
	log := backend.Log()
	selected, switched := slices.Index(log, "select @1"), slices.Index(log, "switch $1 /dev/ttys009")
	if selected < 0 || switched < selected || slices.Contains(log, "switch $2 /dev/ttys009") {
		t.Fatalf("operations=%q", log)
	}
}
