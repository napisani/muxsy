package core_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

// A fork left as the form opens goes into a new worktree, and its name is the
// daemon's to pick, so a second fork of one session takes the next free name.
func TestAForkAsTheFormOpensGoesInAWorktreeTheDaemonNames(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	fake := &coretest.Fake{}
	c := openWith(fake, session, agents)
	if err := c.OpenFork(core.Entry{Session: session}); err != nil {
		t.Fatal(err)
	}
	form, open := c.Forking()
	if !open || form.Agent.ID != "a%1" || form.Name() != "" || form.Here || c.Mode() != core.ModeForkForm {
		t.Fatalf("form=%+v open=%v mode=%s", form, open, c.Mode())
	}
	task, err := c.ForkInput(core.FormSubmit, "")
	if err != nil || task == nil || !c.Busy() {
		t.Fatalf("task=%v err=%v busy=%v", task, err, c.Busy())
	}
	if finished, ok := task().(core.ForkFinished); !ok || finished.Err != nil {
		t.Fatalf("finished=%+v", finished)
	}
	if want := []api.ForkParams{{Agent: "a%1"}}; !reflect.DeepEqual(fake.Forks, want) {
		t.Fatalf("forks=%+v", fake.Forks)
	}
	if want := []api.SessionRef{{Host: api.LocalHost, ID: "$fork"}}; !reflect.DeepEqual(fake.Switched, want) {
		t.Fatalf("switched=%v", fake.Switched)
	}
}

func TestAForkFormTakesANamePlacePromptAndTuning(t *testing.T) {
	session, agents := agentsIn("supermicro", []string{"%1"}, "%1")
	fake := &coretest.Fake{}
	c := openWith(fake, session, agents)
	if err := c.OpenFork(core.Entry{Session: session}); err != nil {
		t.Fatal(err)
	}
	c.ForkInput("", "web-retryX")
	c.ForkInput(core.FormBackspace, "")
	c.ForkInput(core.FormNext, "")
	c.ForkInput(core.FormChooseNext, "")
	c.ForkInput(core.FormNext, "")
	c.ForkPaste("try the other way\nthen test")
	c.ForkInput(core.FormNext, "")
	c.ForkPaste("reviewer")
	c.ForkInput(core.FormNext, "")
	c.ForkPaste("highx")
	c.ForkInput(core.FormBackspace, "")
	task, err := c.ForkInput(core.FormSubmit, "")
	if err != nil || task == nil {
		t.Fatalf("task=%v err=%v", task, err)
	}
	task()
	want := api.ForkParams{AgentTuning: api.AgentTuning{Model: "reviewer", Effort: "high"}, Agent: "supermicro/a%1", Name: "web-retry", Here: true, Prompt: "try the other way\nthen test"}
	if len(fake.Forks) != 1 || !reflect.DeepEqual(fake.Forks[0], want) {
		t.Fatalf("forks=%+v", fake.Forks)
	}
	if want := []api.SessionRef{{Host: "supermicro", ID: "$fork"}}; !reflect.DeepEqual(fake.Switched, want) {
		t.Fatalf("switched=%v", fake.Switched)
	}
}

func TestOnlyARowWithAnAgentForks(t *testing.T) {
	session, _ := agentsIn(api.LocalHost, []string{"%1"})
	c := openWith(&coretest.Fake{}, session, nil)
	var none *core.NoTargetError
	if err := c.OpenFork(core.Entry{Session: session}); !errors.As(err, &none) || c.Mode() == core.ModeForkForm {
		t.Fatalf("err=%v mode=%s", err, c.Mode())
	}

	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	c = openWith(&coretest.Fake{}, session, agents)
	if err := c.OpenFork(core.Entry{Session: session}); err != nil {
		t.Fatal(err)
	}
	c.ForkInput(core.FormCancel, "")
	if _, open := c.Forking(); open {
		t.Fatal("cancel left the form open")
	}
}
