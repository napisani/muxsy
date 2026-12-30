package daemon_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
)

// claudeFile is a session file under way, and add writes its next record.
func claudeFile(t *testing.T) (path string, add func(kind, content string)) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "session.jsonl")
	at, place := time.Now().UTC(), 0
	return path, func(kind, content string) {
		t.Helper()
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		place, at = place+1, at.Add(time.Second)
		stop := ""
		if kind == "assistant" && !strings.Contains(content, "tool_use") {
			stop = `,"stop_reason":"end_turn"`
		}
		_, _ = fmt.Fprintf(file, `{"type":%q,"uuid":"u%d","parentUuid":"u%d","timestamp":%q,"message":{"role":%q%s,"content":%s}}`+"\n",
			kind, place, place-1, at.Format(time.RFC3339Nano), kind, stop, content)
	}
}

func said(text string) string { return fmt.Sprintf(`[{"type":"text","text":%q}]`, text) }

func TestAConversationIsReadPageByPageWithWhoSentWhat(t *testing.T) {
	t.Parallel()
	path, add := claudeFile(t)
	for turn := range 12 {
		add("user", fmt.Sprintf("%q", fmt.Sprintf("ask %d", turn+1)))
		add("assistant", said(fmt.Sprintf("answer %d", turn+1)))
	}
	from := delivery.Sender{ID: "a7", Kind: "pi", Session: "web", Host: "testhost"}
	add("user", fmt.Sprintf("%q", delivery.Envelope(from, "and the tests?", time.Now())))
	add("assistant", `[{"type":"text","text":"Running them."},{"type":"tool_use","name":"Bash","input":{"command":"make check"}}]`)

	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, agentBackend(), nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+path+`"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`))
	client := dial(t, paths)
	page, err := client.History(t.Context(), api.HistoryParams{Agent: "a1"})
	if err != nil || len(page.Turns) != 10 || page.Older == "" || page.Problem != "" {
		t.Fatalf("latest page: %d turns, %+v %v", len(page.Turns), page, err)
	}
	last := page.Turns[9]
	if last.Prompt != "and the tests?" || last.From != "a7" || !last.Running || last.Answer != "" || last.StepCount != 2 || last.Steps[1] != (api.TurnStep{Tool: "Bash", Text: "make check"}) {
		t.Fatalf("the turn under way: %+v", last)
	}
	if first := page.Turns[0]; first.Prompt != "ask 4" || first.Answer != "answer 4" || first.Running || first.Outcome != api.OutcomeOK {
		t.Fatalf("an older turn: %+v", first)
	}
	older, err := client.History(t.Context(), api.HistoryParams{Agent: "a1", Before: page.Older})
	if err != nil || len(older.Turns) != 3 || older.Turns[0].Prompt != "ask 1" || older.Turns[2].Prompt != "ask 3" {
		t.Fatalf("the page before: %+v %v", older, err)
	}

	// The turn's report brings its answer before the file has it.
	report(t, paths, claudeLine("%$1", "Stop", `,"turn":"p1","reply":"They pass."`))
	page, err = client.History(t.Context(), api.HistoryParams{Agent: "a1", Limit: 1})
	if err != nil || len(page.Turns) != 1 || page.Turns[0].ID != last.ID || page.Turns[0].Answer != "They pass." || page.Turns[0].Running {
		t.Fatalf("the turn ended: %+v %v", page, err)
	}
	for _, params := range []api.HistoryParams{{Agent: "a1", Limit: 51}, {Agent: "a1", Before: "elsewhere"}, {Agent: "a99"}} {
		if _, err := client.History(t.Context(), params); err == nil {
			t.Errorf("%+v was answered", params)
		}
	}
}

func TestARecordMuxsyCannotMakeOutSaysSo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(`{"kind":"a format from the future"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, agentBackend(), nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+path+`"`))
	client := dial(t, paths)
	if page, err := client.History(t.Context(), api.HistoryParams{Agent: "a1"}); err != nil || page.Problem != "" || len(page.Turns) != 0 {
		t.Fatalf("an agent not asked anything: %+v %v", page, err)
	}
	report(t, paths, claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`), claudeLine("%$1", "Stop", `,"turn":"p1","reply":"Done."`))
	page, err := client.History(t.Context(), api.HistoryParams{Agent: "a1"})
	if err != nil || !strings.Contains(page.Problem, "found no conversation in claude's own record") {
		t.Fatalf("page=%+v err=%v", page, err)
	}
}

// After /clear the agent writes another file, which nothing was asked in yet.
func TestANewConversationIsEmptyNotUnreadable(t *testing.T) {
	t.Parallel()
	path, add := claudeFile(t)
	add("user", `"ask"`)
	add("assistant", said("answer"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, agentBackend(), nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+path+`"`), claudeLine("%$1", "UserPromptSubmit", `,"turn":"p1"`),
		claudeLine("%$1", "Stop", `,"turn":"p1","reply":"answer","transcript":"`+path+`"`))
	client := dial(t, paths)
	if page, err := client.History(t.Context(), api.HistoryParams{Agent: "a1"}); err != nil || len(page.Turns) != 1 {
		t.Fatalf("before: %+v %v", page, err)
	}
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"clear","transcript":"`+path+`.next"`))
	if page, err := client.History(t.Context(), api.HistoryParams{Agent: "a1"}); err != nil || len(page.Turns) != 0 || page.Problem != "" {
		t.Fatalf("after: %+v %v", page, err)
	}
}

func TestARecordThatCannotBeOpenedSaysSo(t *testing.T) {
	t.Parallel()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, agentBackend(), nil))
	report(t, paths, claudeLine("%$1", "SessionStart", `,"detail":"startup","transcript":"`+t.TempDir()+`"`))
	page, err := dial(t, paths).History(t.Context(), api.HistoryParams{Agent: "a1"})
	if err != nil || !strings.Contains(page.Problem, "is no regular file") {
		t.Fatalf("page=%+v err=%v", page, err)
	}
}
