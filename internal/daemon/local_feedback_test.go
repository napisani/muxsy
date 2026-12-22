package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func TestFeedbackStaysLocalAndCannotBeSubmittedByAPairing(t *testing.T) {
	ctx := t.Context()
	state := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", state)
	log := sqlitetest.Open(t).AuditLog()
	s := &Server{deps: Deps{UIConfig: settingValues{"dev_feedback": true}, Audit: log}}
	if err := log.Append(ctx, audit.Entry{Time: time.Now(), Action: "session.list"}); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(ctx, audit.Entry{Time: time.Now(), Action: api.AuditFeedbackUser, Detail: "Legacy report"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []api.PairingKind{api.PairBrowser, api.PairPeer} {
		paired := context.WithValue(ctx, pairingKindKey{}, kind)
		paired = context.WithValue(paired, pairingKey{}, "paired")
		err := s.submitFeedback(paired, api.FeedbackParams{Text: "Remote report"})
		assertFeedbackError(t, err, api.CodeForbidden)
		entries, err := s.auditQuery(paired, audit.Filter{Limit: 1})
		if err != nil || len(entries) != 1 || entries[0].Action != "session.list" {
			t.Fatalf("%s could not read the latest non-feedback entry: %+v, %v", kind, entries, err)
		}
		entries, err = s.auditQuery(paired, audit.Filter{Action: "feedback"})
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s can read feedback: %+v, %v", kind, entries, err)
		}
	}
	if _, err := os.Stat(filepath.Join(state, "feedback")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused report created an inbox: %v", err)
	}
}

func TestFeedbackRejectsInvalidEntriesWithoutRecordingThem(t *testing.T) {
	ctx := t.Context()
	state := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", state)
	s := &Server{deps: Deps{UIConfig: settingValues{"dev_feedback": true}}}
	for _, p := range []api.FeedbackParams{
		{Text: "   "},
		{Text: strings.Repeat("ü", api.MaxFeedbackBytes/2+1)},
		{Text: "Unprintable target", Tool: "session_list\x1b"},
	} {
		err := s.submitFeedback(ctx, p)
		assertFeedbackError(t, err, api.CodeInvalidParams)
	}
	err := s.recordToolIntent(ctx, api.ToolIntentParams{Tool: "session_list", Intent: "Not an MCP connection"})
	assertFeedbackError(t, err, api.CodeForbidden)
	if _, err := os.Stat(filepath.Join(state, "feedback")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid feedback created an inbox: %v", err)
	}
}

func TestFeedbackChannelsShareTheLiveOptInAndExplicitReportLimit(t *testing.T) {
	state := t.TempDir()
	t.Setenv("MUXSY_STATE_DIR", state)
	config := settingValues{"dev_feedback": true}
	s := New(Deps{Self: "lab", UIConfig: config, Logger: slog.New(slog.DiscardHandler)})
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	mcp := context.WithValue(t.Context(), mcpCaller{}, true)
	intent := api.ToolIntentParams{Tool: "session_list", Intent: "Find a session"}
	for range feedbackPerMinute {
		if err := s.recordToolIntent(mcp, intent); err != nil {
			t.Fatal(err)
		}
	}
	err := s.recordToolIntent(mcp, intent)
	assertFeedbackError(t, err, api.CodeDisabled)
	for i := range feedbackPerMinute - 2 {
		if err := s.uiFeedback(browser, api.UIFeedbackParams{
			ID: fmt.Sprintf("%032x", i), Message: "Browser report",
			Context: api.FeedbackContext{CapturedAt: time.Now(), View: "inbox", Layout: "phone", Width: 390, Height: 844},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ctx := range []context.Context{mcp, t.Context()} {
		if err := s.submitFeedback(ctx, api.FeedbackParams{Text: "Local report\r\n## Untrusted"}); err != nil {
			t.Fatal(err)
		}
	}
	err = s.submitFeedback(mcp, api.FeedbackParams{Text: "Too many"})
	assertFeedbackError(t, err, api.CodeDisabled)
	notes, err := filepath.Glob(filepath.Join(state, "feedback", "*.md"))
	if err != nil || len(notes) != feedbackPerMinute {
		t.Fatalf("expected a shared inbox, got %v, %v", notes, err)
	}
	var unverified int
	for _, path := range notes {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"caller": "unverified"`) {
			unverified++
			if !strings.Contains(string(data), "CLI feedback") {
				t.Fatalf("expected CLI note, got %s", data)
			}
		}
	}
	if unverified != 1 {
		t.Fatalf("got %d unverified notes, want one CLI note without tracking", unverified)
	}
}

func assertFeedbackError(t *testing.T, err error, code int) {
	t.Helper()
	var rpcErr *api.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != code {
		t.Fatalf("error = %v, want code %d", err, code)
	}
}
