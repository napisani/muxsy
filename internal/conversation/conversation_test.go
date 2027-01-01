package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/agents/pi"
	"github.com/napisani/muxsy/internal/command"
)

var began = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

// record is a program that keeps the turns a test gives it.
type record struct {
	agents.Program
	turns func(before string, limit int) ([]agents.Turn, error)
}

func (r record) Turns(_ context.Context, _ agents.HistorySource, before string, limit int) ([]agents.Turn, error) {
	return r.turns(before, limit)
}

// reading is a Reader of an agent whose program is program, and what it joins.
func reading(program agents.Program, change func(*Sources)) *Reader {
	from := Sources{
		Program: func(string) (agents.Program, bool) { return program, program != nil },
		Sent:    func(string) []delivery.Send { return nil },
		Reply:   func(agents.Agent) (string, error) { return "", nil },
	}
	if change != nil {
		change(&from)
	}
	return NewReader(from)
}

func having(turns ...agents.Turn) record {
	return record{turns: func(string, int) ([]agents.Turn, error) { return turns, nil }}
}

func onFile(t *testing.T) agents.Agent {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	return agents.Agent{ID: "a1", Kind: "pi", Transcript: path, State: agents.Settled}
}

func pageOf(t *testing.T, r *Reader, agent agents.Agent, at api.HistoryParams) api.History {
	t.Helper()
	page, err := r.Page(t.Context(), agent, at)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestClientsAskingTogetherShareOneReading(t *testing.T) {
	reads := 0
	reader := reading(record{turns: func(string, int) ([]agents.Turn, error) {
		reads++
		time.Sleep(10 * time.Millisecond)
		return []agents.Turn{{ID: "a", Cursor: "3|"}}, nil
	}}, nil)
	agent := onFile(t)
	var asking sync.WaitGroup
	for range 8 {
		asking.Go(func() {
			page, err := reader.Page(t.Context(), agent, api.HistoryParams{})
			if err != nil || len(page.Turns) != 1 || page.Older != "3|" {
				t.Errorf("%+v %v", page, err)
			}
		})
	}
	asking.Wait()
	if reads != 1 {
		t.Fatalf("read %d times", reads)
	}
}

func TestARecordIsReadAgainOnlyOnceItCanSayMore(t *testing.T) {
	now, reads := began, 0
	var took time.Duration
	var fails error
	reader := reading(record{turns: func(string, int) ([]agents.Turn, error) {
		reads++
		now = now.Add(took)
		return nil, fails
	}}, func(from *Sources) {
		from.Command = func(agents.Kind) ([]string, error) { return []string{"opencode"}, nil }
		from.Run = command.Local{}
	})
	reader.now = func() time.Time { return now }
	filed := onFile(t)
	grow := func() {
		text, err := os.ReadFile(filed.Transcript)
		if err == nil {
			err = os.WriteFile(filed.Transcript, append(text, 'x'), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	unfiled := agents.Agent{ID: "a2", Kind: "opencode", Session: "s"}
	for _, step := range []struct {
		what   string
		later  time.Duration
		change func()
		agent  *agents.Agent
		took   time.Duration
		err    error
		reads  int
	}{
		{"a failure is not kept", 0, nil, &filed, 0, errors.New("no"), 1},
		{"first", 0, nil, &filed, time.Second, nil, 2},
		{"unchanged", time.Hour, nil, &filed, 0, nil, 2},
		{"changed long after", 0, grow, &filed, time.Second, nil, 3},
		{"changed soon after a slow reading", 5 * time.Second, grow, &filed, 0, nil, 3},
		{"its turn ended", 0, func() { filed.Settles++ }, &filed, time.Second, nil, 4},
		{"no file, first", 0, nil, &unfiled, time.Second, nil, 5},
		{"no file, asked soon after", 2 * time.Second, nil, &unfiled, 0, nil, 5},
		{"no file, asked long after", time.Hour, nil, &unfiled, 0, nil, 6},
	} {
		now = now.Add(step.later)
		if step.change != nil {
			step.change()
		}
		took, fails = step.took, step.err
		if _, err := reader.Page(t.Context(), *step.agent, api.HistoryParams{}); err != nil || reads != step.reads {
			t.Fatalf("%s: read %d times, want %d (%v)", step.what, reads, step.reads, err)
		}
	}
}

func TestAPageHoldsWhatAPersonLooksForAndNoMore(t *testing.T) {
	long := strings.Repeat("é", maxTurnText)
	steps := make([]agents.Step, maxTurnSteps+50)
	for index := range steps {
		steps[index] = agents.Step{Tool: "bash", Text: "cd app\n" + strings.Repeat("x", 900), Call: "c", Output: strings.Repeat("o", 1000)}
	}
	steps[len(steps)-1] = agents.Said(long)
	reader := reading(having(agents.Turn{Prompt: long, Answer: long, Outcome: agents.OK, Steps: steps}), nil)
	turn := pageOf(t, reader, onFile(t), api.HistoryParams{Detail: true}).Turns[0]
	if len(turn.Prompt) > maxTurnText || len(turn.Answer) > maxTurnText || !turn.Cut {
		t.Fatalf("a prompt of %d and an answer of %d bytes, cut %v", len(turn.Prompt), len(turn.Answer), turn.Cut)
	}
	text, detail := 0, 0
	for _, step := range turn.Steps {
		text += len(step.Text)
		detail += len(step.Call) + len(step.Output)
	}
	if len(turn.Steps) != maxTurnSteps || turn.StepCount != maxTurnSteps+50 || text > maxStepsText+maxTurnSteps*len("cd app") || detail > maxTurnDetail {
		t.Fatalf("%d of %d steps, %d bytes of text and %d of detail", len(turn.Steps), turn.StepCount, text, detail)
	}
	early, late := turn.Steps[0], turn.Steps[maxTurnSteps-2]
	if early.Text != "cd app" || early.Output != "" || late.Text != steps[0].Text || late.Output == "" {
		t.Fatalf("an early step is %q and a late one %d bytes", early.Text, len(late.Text))
	}
}

func TestStepsShowTheirDetailOnlyToAClientThatAsks(t *testing.T) {
	const id = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	reader := reading(having(agents.Turn{Outcome: agents.OK, Steps: []agents.Step{{Tool: "mcp__muxsy__widget_open", Call: "c1", Output: `{"id":"` + id + `","revision":1}`}}}), nil)
	agent := onFile(t)
	for _, detail := range []bool{false, true, false} {
		step := pageOf(t, reader, agent, api.HistoryParams{Detail: detail}).Turns[0].Steps[0]
		if (step.Output != "") != detail || (step.Call != "") != detail || step.Widget != id {
			t.Fatalf("detail %v: %+v", detail, step)
		}
	}
}

func TestAPromptIsShownAsItsSenderWroteIt(t *testing.T) {
	typed := delivery.Envelope(delivery.Sender{ID: "a7", Kind: "pi"}, "run the tests", began)
	sends := []delivery.Send{
		{ID: "m2", Text: typed, Message: "sent again", From: "a7", Created: began.Add(time.Minute)},
		{ID: "m1", Text: typed, Message: "run the tests", From: "a7", Cause: "nightly", Created: began.Add(-time.Second)},
	}
	prompt := agents.Turn{Prompt: typed, Began: began, Outcome: agents.OK}
	for name, want := range map[string]struct {
		sends      []delivery.Send
		automation string
	}{"its send is kept": {sends, "nightly"}, "only its wrapping is left": {nil, ""}} {
		reader := reading(having(prompt), func(from *Sources) { from.Sent = func(string) []delivery.Send { return want.sends } })
		turn := pageOf(t, reader, onFile(t), api.HistoryParams{}).Turns[0]
		if turn.Prompt != "run the tests" || turn.From != "a7" || turn.Automation != want.automation {
			t.Errorf("%s: %+v", name, turn)
		}
	}
}

func TestTheTurnUnderWayIsCompletedByWhatItsAgentReported(t *testing.T) {
	reader := reading(having(agents.Turn{ID: "1"}, agents.Turn{ID: "2"}), nil)
	agent := onFile(t)
	agent.State = agents.Working
	if turns := pageOf(t, reader, agent, api.HistoryParams{}).Turns; turns[0].Running || !turns[1].Running {
		t.Fatalf("working: %+v", turns)
	}
	agent.State, agent.Reply = agents.Settled, "Done."
	if turns := pageOf(t, reader, agent, api.HistoryParams{}).Turns; turns[1].Running || turns[1].Answer != "Done." {
		t.Fatalf("settled: %+v", turns)
	}
	if turns := pageOf(t, reader, agent, api.HistoryParams{Before: "x"}).Turns; turns[1].Answer != "" {
		t.Fatalf("an older page took the latest answer: %+v", turns)
	}
}

func TestAConversationThatCannotBeReadSaysWhy(t *testing.T) {
	agent := onFile(t)
	bad := record{turns: func(before string, _ int) ([]agents.Turn, error) {
		if before != "" {
			return nil, agents.ErrBadCursor
		}
		return nil, errors.New("is no regular file")
	}}
	for name, one := range map[string]struct {
		reader *Reader
		agent  agents.Agent
		want   string
	}{
		"no historian":        {reading(struct{ agents.Program }{pi.Program{}}, nil), agent, "keeps no conversation"},
		"an unknown program":  {reading(nil, nil), agent, "does not know"},
		"a record that fails": {reading(bad, nil), agent, "is no regular file"},
		"an answer alone":     {reading(having(), func(from *Sources) { from.Reply = func(agents.Agent) (string, error) { return "Hi", nil } }), agent, "found no conversation"},
		"nothing said yet":    {reading(having(), nil), agent, ""},
		"no record yet":       {reading(having(), nil), agents.Agent{ID: "a1"}, ""},
	} {
		if page := pageOf(t, one.reader, one.agent, api.HistoryParams{}); page.Turns == nil || (page.Problem == "") != (one.want == "") || !strings.Contains(page.Problem, one.want) {
			t.Errorf("%s: %+v", name, page)
		}
	}
	for _, at := range []api.HistoryParams{{Limit: 51}, {Limit: -1}, {Before: "elsewhere"}} {
		if _, err := reading(bad, nil).Page(t.Context(), agent, at); err == nil {
			t.Errorf("%+v was answered", at)
		}
	}
}
