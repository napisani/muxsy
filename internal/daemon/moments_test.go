package daemon_test

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/hook"
)

// heardHooks passes each agent event's payload to a channel.
type heardHooks chan hook.Table

func (h heardHooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	for _, payload := range payloads {
		payload["event"] = spec.Name
		h <- payload
	}
	return make([]hook.Result, len(payloads))
}

func nextHeard(t *testing.T, heard heardHooks) hook.Table {
	t.Helper()
	select {
	case payload := <-heard:
		return payload
	case <-time.After(5 * time.Second):
		t.Fatal("no agent event fired")
		return nil
	}
}

func TestAgentEventsFireForATurnEndingAQuestionAndAnExit(t *testing.T) {
	heard := make(heardHooks, 8)
	backend := agentBackend()
	deps := daemontest.Deps(t, backend, nil)
	deps.Hooks = heard
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup"`),
		claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "Stop", `,"turn":"p1"`))
	settled := nextHeard(t, heard)
	if settled["event"] != "agent.settled" || settled["session"] != "alpha" || settled["outcome"] != "ok" || settled["agent"] != "a1" || settled["host"] != "testhost" {
		t.Fatalf("settled=%v", settled)
	}
	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p2"`), claudeLine("%$1", "PermissionRequest", `,"tool":"Bash"`))
	if asked := nextHeard(t, heard); asked["event"] != "agent.asked" || asked["outcome"] != "" {
		t.Fatalf("asked=%v", asked)
	}
	report(t, paths, claudeLine("%$1", "SessionEnd", ""))
	if exited := nextHeard(t, heard); exited["event"] != "agent.exited" || exited["session"] != "alpha" || exited["kind"] != "claude" {
		t.Fatalf("exited=%v", exited)
	}
}
