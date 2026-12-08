package daemon_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// forkBackend is one session whose pane runs in dir.
func forkBackend(dir string) *muxtest.Backend {
	session := muxtest.Session("$1", "alpha")
	session.Windows[0].Panes[0].Dir = dir
	return muxtest.New(session)
}

func TestAForkHereStartsTheAgentsKindOnACopyOfItsConversation(t *testing.T) {
	dir := t.TempDir()
	backend := forkBackend(dir)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`))
	client := dial(t, paths)
	started, err := client.Fork(context.Background(), api.ForkParams{Agent: "a1", Here: true, Prompt: "try the other way"})
	if err != nil || started.Agent == "" || started.SessionName != "alpha-fork" || started.Send == "" {
		t.Fatalf("started=%+v err=%v", started, err)
	}
	created := backend.Created[len(backend.Created)-1]
	if created.Dir != dir || !slices.Equal(created.Command[:4], []string{"claude", "--resume", "s-%$1", "--fork-session"}) {
		t.Fatalf("created=%+v", created)
	}
}

func TestAnAgentWithNoConversationCannotFork(t *testing.T) {
	backend := forkBackend(t.TempDir())
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	report(t, paths, `{"v":1,"agent":"claude","pane":"%$1","event":"SessionStart","detail":"startup"}`)
	client := dial(t, paths)
	_, err := client.Fork(context.Background(), api.ForkParams{Agent: "a1", Here: true})
	if rpcErr, ok := errors.AsType[*api.Error](err); !ok || rpcErr.Code != api.CodeInvalidParams || !strings.Contains(rpcErr.Message, "no conversation") {
		t.Fatalf("err=%v", err)
	}
}
