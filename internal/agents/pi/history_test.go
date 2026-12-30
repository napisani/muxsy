package pi

import (
	"testing"

	"github.com/napisani/muxsy/internal/agents/agentstest"
)

func TestTurnsOfASessionFile(t *testing.T) {
	agentstest.Expect(t, agentstest.FileTurns(t, Program{},
		`{"type":"session","id":"s","timestamp":"2026-12-29T10:00:00Z","cwd":"/src","version":3}`,
		`{"type":"model_change","id":"m","parentId":null,"timestamp":"2026-12-29T10:00:00Z","modelId":"x"}`,
		`{"type":"message","id":"a","parentId":"m","timestamp":"2026-12-29T10:00:01Z","message":{"role":"user","content":[{"type":"text","text":"fix it"},{"type":"image","data":"AAAA"}]}}`,
		`{"type":"message","id":"b","parentId":"a","timestamp":"2026-12-29T10:00:02Z","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Looking."},{"type":"toolCall","id":"1","name":"bash","arguments":{"command":"ls","timeout":5}}]}}`,
		`{"type":"message","id":"c","parentId":"b","timestamp":"2026-12-29T10:00:03Z","message":{"role":"toolResult","toolCallId":"1","content":[{"type":"text","text":"a.go"}]}}`,
		`{"type":"custom","customType":"checkpoint","data":{},"id":"d","parentId":"c","timestamp":"2026-12-29T10:00:03Z"}`,
		`{"type":"message","id":"e","parentId":"d","timestamp":"2026-12-29T10:00:04Z","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"Fixed."}]}}`,
		`{"type":"message","id":"f","parentId":"e","timestamp":"2026-12-29T10:01:00Z","message":{"role":"user","content":"taken back"}}`,
		`{"type":"compaction","id":"g","parentId":"e","timestamp":"2026-12-29T10:02:00Z","summary":"what was said"}`,
		`{"type":"message","id":"h","parentId":"g","timestamp":"2026-12-29T10:03:00Z","message":{"role":"user","content":"and that"}}`,
		`{"type":"message","id":"i","parentId":"h","timestamp":"2026-12-29T10:03:01Z","message":{"role":"assistant","stopReason":"aborted","content":[{"type":"text","text":"Half"}]}}`,
		`{"type":"from_the_future","id":"j","parentId":"i","timestamp":"2026-12-29T10:03:02Z"}`,
	), "and that [] Half aborted", "fix it\n\n[image] [Looking.; bash ls] Fixed. ok")
}
