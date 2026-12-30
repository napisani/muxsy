package daemon

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

func TestClientsAskingTogetherShareOneReading(t *testing.T) {
	var cache historyCache
	var reads int
	var asking sync.WaitGroup
	for range 8 {
		asking.Go(func() {
			page, err := cache.page(historyKey{record: "r", limit: 10}, historyVersion{size: 5}, time.Now, func() ([]agents.Turn, error) {
				reads++
				time.Sleep(10 * time.Millisecond)
				return []agents.Turn{{ID: "a", Cursor: "3|"}}, nil
			})
			if err != nil || len(page.turns) != 1 || page.older != "3|" {
				t.Errorf("%+v %v", page, err)
			}
		})
	}
	asking.Wait()
	if reads != 1 {
		t.Fatalf("read %d times", reads)
	}
}

func TestAPageIsReadAgainOnceItsRecordOrTurnMovedOn(t *testing.T) {
	var cache historyCache
	at, reads := time.Unix(1000, 0), 0
	ask := func(version historyVersion, took time.Duration, err error) {
		_, _ = cache.page(historyKey{record: "r"}, version, func() time.Time { return at }, func() ([]agents.Turn, error) {
			reads++
			at = at.Add(took)
			return nil, err
		})
	}
	for _, step := range []struct {
		what    string
		later   time.Duration
		version historyVersion
		took    time.Duration
		err     error
		reads   int
	}{
		{"a failure is not kept", 0, historyVersion{size: 1}, 0, errors.New("no"), 1},
		{"first", 0, historyVersion{size: 1}, time.Second, nil, 2},
		{"unchanged", time.Hour, historyVersion{size: 1}, 0, nil, 2},
		{"changed long after", 0, historyVersion{size: 2}, time.Second, nil, 3},
		{"changed soon after a slow reading", 5 * time.Second, historyVersion{size: 3}, 0, nil, 3},
		{"its turn ended", 0, historyVersion{size: 3, settles: 1}, time.Second, nil, 4},
		{"no file, asked long after", time.Hour, historyVersion{settles: 1}, time.Second, nil, 5},
		{"no file, asked soon after", 2 * time.Second, historyVersion{settles: 1}, 0, nil, 5},
	} {
		at = at.Add(step.later)
		if ask(step.version, step.took, step.err); reads != step.reads {
			t.Fatalf("%s: read %d times, want %d", step.what, reads, step.reads)
		}
	}
}

func TestAPageKeepsNoMoreThanItSends(t *testing.T) {
	long := strings.Repeat("é", maxTurnText)
	steps := make([]agents.Step, maxTurnSteps+50)
	for index := range steps {
		steps[index] = agents.Step{Tool: "bash", Text: "cd app\n" + strings.Repeat("x", 900)}
	}
	steps[len(steps)-1] = agents.Said(long)
	kept := keep([]agents.Turn{{Prompt: long, Answer: long, Steps: steps}}).turns[0]
	if len(kept.Prompt) > maxTurnText || len(kept.Answer) > maxTurnText || len(kept.typed) > maxTurnText || !kept.Cut {
		t.Fatalf("kept %d, %d and %d bytes", len(kept.Prompt), len(kept.Answer), len(kept.typed))
	}
	sent := 0
	for _, step := range kept.Steps {
		sent += len(step.Text)
	}
	if len(kept.Steps) != maxTurnSteps || kept.StepCount != maxTurnSteps+50 || sent > maxStepsText+maxTurnSteps*len("cd app") {
		t.Fatalf("%d of %d steps, %d bytes", len(kept.Steps), kept.StepCount, sent)
	}
	if early, late := kept.Steps[0].Text, kept.Steps[maxTurnSteps-2].Text; early != "cd app" || late != steps[0].Text {
		t.Fatalf("an early step is %q and a late one %d bytes", early, len(late))
	}
}
