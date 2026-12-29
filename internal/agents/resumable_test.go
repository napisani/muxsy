package agents_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/claude"
	"github.com/napisani/muxsy/internal/agents/opencode"
)

func TestAConversationIsReopenedFromItsFileOrItsProgramsOwnStore(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		program agents.Program
		c       agents.Conversation
		ok      bool
	}{
		"a session file":           {claude.Program{}, agents.Conversation{ID: "s1", Transcript: file}, true},
		"no session file":          {claude.Program{}, agents.Conversation{ID: "s1"}, false},
		"a session file that went": {claude.Program{}, agents.Conversation{ID: "s1", Transcript: file + ".gone"}, false},
		"no conversation":          {opencode.Program{}, agents.Conversation{}, false},
		"a program's own store":    {opencode.Program{}, agents.Conversation{ID: "ses_1"}, true},
	} {
		if err := agents.CheckResumable(test.program, test.c); (err == nil) != test.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
