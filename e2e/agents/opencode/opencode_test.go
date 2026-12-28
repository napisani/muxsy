package opencode_test

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/opencode"
)

//go:embed testdata/tui-host.mjs
var host []byte

func TestInstalledPluginReportsOnlyTheActiveSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	program := opencode.Program{}
	for file, data := range map[string][]byte{
		"adapter.mjs": program.Adapter(),
		"host.mjs":    host,
		"muxsy": []byte(`#!/bin/sh
case "$*" in
  'internal agent-context') test "$REPORTING_CONTEXT" = available ;;
  'internal agent-event opencode') cat >> "$HOOK_LOG"; printf '\n' >> "$HOOK_LOG" ;;
  *) exit 2 ;;
esac
`),
	} {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(dir, "hooks.jsonl")
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(dir, "host.mjs"))
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOOK_LOG="+log)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plugin host: %v\n%s", err, out)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	var replies []string
	var agent agents.Agent
	for line := range strings.Lines(string(data)) {
		event, ok := program.FromHook([]byte(line))
		if !ok || event.Session != "ses_test" || event.Selection.Model != "test/demo" || event.Selection.Effort != "high" {
			t.Fatalf("unexpected report: %s", line)
		}
		if event.Dir != "/checkout/selected-worktree" || event.Transcript != "" {
			t.Fatalf("expected the native worktree and no reply file: %s", line)
		}
		agent.Apply(program, event, time.Now())
		switch event.Event {
		case "approval":
			if agent.State != agents.AwaitingApproval {
				t.Fatalf("permission report left state %s", agent.State)
			}
		case "question":
			if agent.State != agents.AwaitingInput {
				t.Fatalf("form report left state %s", agent.State)
			}
		case "failed":
			if agent.Outcome != agents.Errored {
				t.Fatalf("failure report left outcome %s", agent.Outcome)
			}
		case "interrupted":
			if agent.Outcome != agents.Aborted {
				t.Fatalf("interrupt report left outcome %s", agent.Outcome)
			}
		}
		if event.Reply != "" {
			replies = append(replies, event.Reply)
		}
		events = append(events, event.Event)
	}
	want := []string{"ready", "started", "approval", "answered", "question", "answered", "succeeded",
		"started", "failed", "started", "interrupted", "detached", "ready", "reply"}
	if !slices.Equal(events, want) {
		t.Fatalf("events=%v want=%v", events, want)
	}
	if !slices.Equal(replies, []string{"final answer", "native reply"}) {
		t.Fatalf("replies=%q", replies)
	}
}
