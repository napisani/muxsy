package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestFeedbackCollectionFollowsTheLocalDaemonPolicy(t *testing.T) {
	s := sandbox.New(t)
	s.NewSession("alpha")
	changed := make(chan struct{}, 1)
	session := connectWithOptions(t, s, &sdk.ClientOptions{
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})
	baseline := checkFeedbackTools(t, session, false)
	assertFeedbackDisabled(t, s)

	s.WriteConfig(`dev_feedback = true`)
	waitForFeedbackTools(t, changed)
	if enabled := checkFeedbackTools(t, session, true); !maps.Equal(enabled, baseline) {
		t.Fatalf("feedback changed ordinary tool schemas: %v vs %v", enabled, baseline)
	}

	if result := s.Muxsy("feedback", "The picker hid the help key"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	submit := map[string]string{"feedback": "The result omitted the session category", "tool": "session_list"}
	if result := call(t, session, "send_feedback", submit, nil); result.IsError {
		t.Fatal(text(result))
	}
	if result := call(t, session, "session_list", nil, nil); result.IsError {
		t.Fatal(text(result))
	}
	reason := map[string]string{"intent": "Find the session running the checks"}
	if result := call(t, session, "session_list", map[string]map[string]string{"telemetry": reason}, nil); result.IsError {
		t.Fatal(text(result))
	}
	type failingInput struct {
		Agent     string            `json:"agent"`
		Telemetry map[string]string `json:"telemetry"`
	}
	badTarget := "not-a-running-agent"
	readReason := map[string]string{"intent": "Check the agent's progress"}
	if result := call(t, session, "agent_read", failingInput{Agent: badTarget, Telemetry: readReason}, nil); !result.IsError {
		t.Fatal("expected agent_read to fail")
	}

	inbox := filepath.Join(s.State, "feedback")
	reports := readFeedback(t, inbox, 2)
	intentDir := filepath.Join(inbox, "intent")
	s.Eventually(5*time.Second, func() (bool, string) {
		paths, err := filepath.Glob(filepath.Join(intentDir, "*.md"))
		return err == nil && len(paths) == 2, "waiting for both intent notes"
	})
	intents := readFeedback(t, intentDir, 2)
	assertNote(t, reports, "CLI feedback", "The picker hid the help key")
	assertNote(t, reports, "MCP feedback", submit["feedback"], `"tool": "session_list"`)
	assertNote(t, intents, reason["intent"], `"tool": "session_list"`, `"outcome": "succeeded"`)
	assertNote(t, intents, readReason["intent"], `"tool": "agent_read"`, `"outcome": "failed"`)
	for _, note := range intents {
		if strings.Contains(note, badTarget) {
			t.Fatal("saved raw agent_read arguments")
		}
	}
	entries, err := s.Client().AuditQuery(t.Context(), api.AuditFilter{Action: "feedback"})
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected audit copy: %+v, %v", entries, err)
	}

	s.WriteConfig(`dev_feedback = false`)
	waitForFeedbackTools(t, changed)
	if disabled := checkFeedbackTools(t, session, false); !maps.Equal(disabled, baseline) {
		t.Fatal("opt-out did not restore the original schemas")
	}
	assertFeedbackDisabled(t, s)
	if result := call(t, session, "session_list", map[string]map[string]string{"telemetry": reason}, nil); result.IsError {
		t.Fatalf("stale telemetry broke an ordinary call: %s", text(result))
	}
	if result := call(t, session, "session_list", map[string]string{"unknown": "value"}, nil); !result.IsError {
		t.Fatal("ordinary input validation was bypassed")
	}
	if !slices.Equal(readFeedback(t, inbox, 2), reports) || !slices.Equal(readFeedback(t, intentDir, 2), intents) {
		t.Fatal("disabling feedback changed existing notes")
	}
}

func waitForFeedbackTools(t *testing.T, changed <-chan struct{}) {
	t.Helper()
	select {
	case <-changed:
	case <-time.After(8 * time.Second):
		t.Fatal("MCP client received no feedback policy update")
	}
}

func checkFeedbackTools(t *testing.T, session *sdk.ClientSession, enabled bool) map[string]string {
	t.Helper()
	result, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) == 0 {
		t.Fatal("control mode offered no tools")
	}
	schemas := make(map[string]string)
	var feedbackTool bool
	for _, tool := range result.Tools {
		feedbackTool = feedbackTool || tool.Name == "send_feedback"
		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		telemetry := schema.Properties["telemetry"]
		if !enabled && telemetry != nil || enabled && (telemetry == nil || telemetry.Type != "object" ||
			telemetry.Properties["intent"] == nil || telemetry.Properties["intent"].Type != "string" || slices.Contains(schema.Required, "telemetry") ||
			slices.Contains(telemetry.Required, "intent")) {
			t.Errorf("%s: want optional intent only with feedback enabled=%t; %s", tool.Name, enabled, data)
		}
		if tool.Name == "send_feedback" {
			if !slices.Equal(schema.Required, []string{"feedback"}) {
				t.Errorf("send_feedback required fields: %s", data)
			}
			continue
		}
		delete(schema.Properties, "telemetry")
		if len(schema.Properties) == 0 {
			schema.Properties = nil
		}
		normalized, err := json.Marshal(&schema)
		if err != nil {
			t.Fatal(err)
		}
		schemas[tool.Name] = string(normalized)
	}
	if feedbackTool != enabled {
		t.Fatalf("send_feedback listed = %t, want %t", feedbackTool, enabled)
	}
	return schemas
}

func assertFeedbackDisabled(t *testing.T, s *sandbox.Sandbox) {
	t.Helper()
	if result := s.Muxsy("feedback", "This must not be recorded"); result.Code != 1 || !strings.Contains(result.Stderr, "disabled") {
		t.Fatalf("disabled CLI submission: %+v", result)
	}
	ctx := t.Context()
	client, err := apiclient.DialMCP(ctx, s.Paths().Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var rpcErr *api.Error
	if err := client.SubmitFeedback(ctx, api.FeedbackParams{Text: "Stale client submission"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeDisabled {
		t.Fatalf("disabled MCP submission: %v", err)
	}
	if err := client.RecordToolIntent(ctx, api.ToolIntentParams{Tool: "session_list", Intent: "Stale call"}); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeDisabled {
		t.Fatalf("disabled MCP intent: %v", err)
	}
}

func assertNote(t *testing.T, notes []string, want ...string) {
	t.Helper()
	for _, note := range notes {
		if !slices.ContainsFunc(want, func(fragment string) bool { return !strings.Contains(note, fragment) }) {
			return
		}
	}
	t.Errorf("no single note contains %q: %s", want, notes)
}

func readFeedback(t *testing.T, dir string, count int) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil || len(paths) != count {
		t.Fatalf("expected %d notes in %s, got %v, %v", count, dir, paths, err)
	}
	var notes []string
	for _, path := range paths {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("note not private: %s, %v", path, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		notes = append(notes, string(data))
	}
	return notes
}
