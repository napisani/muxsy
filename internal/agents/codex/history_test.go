package codex

import (
	"testing"

	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestTurnsOfASessionFile(t *testing.T) {
	agentstest.Expect(t, agentstest.FileTurns(t, Program{},
		`{"timestamp":"2026-12-29T10:00:00Z","type":"session_meta","payload":{"id":"s"}}`,
		`{"timestamp":"2026-12-29T10:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions"}]}}`,
		`{"timestamp":"2026-12-29T10:00:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"fix it"}]}}}`,
		`{"timestamp":"2026-12-29T10:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"Reasoning","id":"r"}}}`,
		`{"timestamp":"2026-12-29T10:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c","command":["/bin/zsh","-lc","go test ./..."],"status":"completed"}}}`,
		`{"timestamp":"2026-12-29T10:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"f","changes":{"b.go":{},"a.go":{}}}}}`,
		`{"timestamp":"2026-12-29T10:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"m","server":"muxsy","tool":"agent_list","arguments":{}}}}`,
		`{"timestamp":"2026-12-29T10:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"p","phase":"commentary","content":[{"type":"Text","text":"Nearly."}]}}}`,
		`{"timestamp":"2026-12-29T10:00:05Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"q","phase":"final_answer","content":[{"type":"Text","text":"Fixed."}]}}}`,
		`{"timestamp":"2026-12-29T10:00:06Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"Fixed."}}`,
		`{"timestamp":"2026-12-29T10:01:00Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"and that"}]}}}`,
		`{"timestamp":"2026-12-29T10:01:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FromTheFuture","id":"z"}}}`,
		`{"timestamp":"2026-12-29T10:01:02Z","type":"event_msg","payload":{"type":"turn_aborted","reason":"interrupted"}}`,
	), "and that []  aborted", "fix it [shell go test ./...; edit a.go, b.go; agent_list; Nearly.] Fixed. ok")
}
