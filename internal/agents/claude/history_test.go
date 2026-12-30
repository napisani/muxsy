package claude

import (
	"testing"

	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestTurnsOfASessionFile(t *testing.T) {
	agentstest.Expect(t, agentstest.FileTurns(t, Program{},
		`{"type":"mode","mode":"normal"}`,
		`{"type":"user","uuid":"a","parentUuid":null,"timestamp":"2026-12-29T10:00:00Z","message":{"role":"user","content":"fix it"}}`,
		`{"type":"user","uuid":"a2","parentUuid":"a","isMeta":true,"timestamp":"2026-12-29T10:00:00Z","message":{"role":"user","content":"a reminder nobody typed"}}`,
		`{"type":"assistant","uuid":"b","parentUuid":"a2","timestamp":"2026-12-29T10:00:01Z","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"1","name":"mcp__custom-tools__bash","input":{"command":"ls"}}]}}`,
		`{"type":"assistant","uuid":"s","parentUuid":null,"isSidechain":true,"timestamp":"2026-12-29T10:00:01Z","message":{"role":"assistant","content":[{"type":"text","text":"a subagent"}]}}`,
		`{"type":"user","uuid":"c","parentUuid":"b","timestamp":"2026-12-29T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"a.go"}]}}`,
		`{"type":"assistant","uuid":"d","parentUuid":"c","timestamp":"2026-12-29T10:00:03Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Fixed."}]}}`,
		`{"type":"system","subtype":"compact_boundary","uuid":"e","parentUuid":null,"logicalParentUuid":"d","timestamp":"2026-12-29T10:01:00Z"}`,
		`{"type":"user","uuid":"f","parentUuid":"e","isCompactSummary":true,"timestamp":"2026-12-29T10:01:00Z","message":{"role":"user","content":"This session is being continued"}}`,
		`{"type":"user","uuid":"g","parentUuid":"f","timestamp":"2026-12-29T10:02:00Z","message":{"role":"user","content":[{"type":"text","text":"and that"}]}}`,
		`{"type":"assistant","uuid":"h","parentUuid":"g","timestamp":"2026-12-29T10:02:01Z","message":{"role":"assistant","content":[{"type":"text","text":"Half"}]}}`,
		`{"type":"user","uuid":"i","parentUuid":"h","timestamp":"2026-12-29T10:02:02Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}`,
		`{"type":"last-prompt","lastPrompt":"and that"}`,
	), "and that [] Half aborted", "fix it [bash ls] Fixed. ok")
}
