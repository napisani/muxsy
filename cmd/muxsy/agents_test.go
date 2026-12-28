package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
)

func TestLongReplyStillReportsTheTurnBoundary(t *testing.T) {
	event := agents.Event{V: agents.EventVersion, Agent: "codex", Event: "Stop", Pane: "%1", Session: "s", Turn: "one"}
	event.Reply = strings.Repeat("x", agents.MaxReportBytes-128)
	event.Selection.Model = strings.Repeat("m", 200)
	for _, reply := range []string{event.Reply, strings.Repeat("&", agents.MaxReportBytes)} {
		event.Reply = reply
		body, err := encodeAgentReport(event)
		if err != nil || len(body) > agents.MaxReportBytes {
			t.Fatalf("size=%d err=%v", len(body), err)
		}
		var got agents.Event
		if err := json.Unmarshal(body, &got); err != nil || got.Event != "Stop" || got.Turn != "one" {
			t.Fatalf("event=%q turn=%q err=%v", got.Event, got.Turn, err)
		}
		if len(reply) < agents.MaxReportBytes && got.Reply != reply {
			t.Fatal("lost a reply that fit without selection")
		}
	}
}
