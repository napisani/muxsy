package automations_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/hook"
)

type table = map[string]hook.Value

func TestTheSettingReadsShorthandAndProgramAutomations(t *testing.T) {
	listed, err := automations.Setting.Decode(table{
		"deps-report": table{
			"host":     "supermicro",
			"schedule": table{"daily": "09:00", "weekdays": []hook.Value{"mon", "fri"}},
			"target":   table{"session": "deps", "dir": "~/code/loancrate", "kind": "claude", "continue_conversation": true},
			"prompt":   "List outdated dependencies.",
		},
		"review-impl": table{
			"host":  "supermicro",
			"event": table{"on": "agent.settled", "session": "impl", "outcome": "ok"},
			"run":   hook.Written(),
			"cap":   5.0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	deps, review := listed[0], listed[1]
	if deps.Name != "deps-report" || deps.Schedule.String() != "daily 09:00 mon,fri" || deps.Target.Recipe.Dir != "~/code/loancrate" || !deps.Target.ContinueConversation ||
		deps.Missed != automations.SkipMissed || deps.Cap != automations.DefaultCap || deps.Timeout != time.Minute || deps.Source != automations.Config {
		t.Fatalf("deps=%+v", deps)
	}
	if !review.Program.Function || review.Event.Outcome != "ok" || review.Cap != 5 {
		t.Fatalf("review=%+v", review)
	}
}

func TestTheSettingNamesTheKeyAMistakeIsAt(t *testing.T) {
	cases := map[string]struct {
		entry table
		path  string
	}{
		"no host":        {table{"schedule": table{"every": "1h"}, "prompt": "p", "target": table{"session": "s"}}, "x.host"},
		"local":          {table{"host": "local", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"session": "s"}}, "x"},
		"two triggers":   {table{"host": "h", "schedule": table{"every": "1h"}, "event": table{"on": "agent.asked"}, "prompt": "p", "target": table{"session": "s"}}, "x"},
		"two forms":      {table{"host": "h", "schedule": table{"every": "1h", "daily": "09:00"}, "prompt": "p", "target": table{"session": "s"}}, "x"},
		"run and prompt": {table{"host": "h", "schedule": table{"every": "1h"}, "run": hook.Written(), "prompt": "p", "target": table{"session": "s"}}, "x"},
		"thirty seconds": {table{"host": "h", "schedule": table{"every": "30s"}, "prompt": "p", "target": table{"session": "s"}}, "x"},
		"unknown key":    {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"session": "s"}, "when": "now"}, "x"},
		"run not a fn":   {table{"host": "h", "schedule": table{"every": "1h"}, "run": "print(1)"}, "x.run"},
		"prompt nowhere": {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p"}, "x"},
		"unknown event":  {table{"host": "h", "event": table{"on": "agent.thinking"}, "prompt": "p", "target": table{"session": "s"}}, "x.event.on"},
		"close reused":   {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"session": "s"}, "close_after": "10m"}, "x"},
		"close at once":  {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"new": "s-{date}"}, "close_after": "0s"}, "x"},
		"close in days":  {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"new": "s-{date}"}, "close_after": "1d"}, "x"},
		"continue new":   {table{"host": "h", "schedule": table{"every": "1h"}, "prompt": "p", "target": table{"new": "s-{date}", "continue_conversation": true}}, "x"},
	}
	for name, c := range cases {
		_, err := automations.Setting.Decode(table{"x": c.entry})
		var decodeErr *hook.DecodeError
		if !errors.As(err, &decodeErr) || strings.TrimPrefix(decodeErr.Path, ".") != c.path {
			t.Errorf("%s: err=%v", name, err)
		}
	}
}

func TestARuntimeAutomationIsCheckedAsInitLuasIs(t *testing.T) {
	for name, entry := range map[string]automations.Entry{
		"unknown event": {
			Host:   "h",
			Event:  automations.EventSpec{On: "agent.setteld"},
			Prompt: "p",
			Target: automations.TargetSpec{Session: "s"},
		},
		"bad outcome": {
			Host:   "h",
			Event:  automations.EventSpec{On: "agent.settled", Outcome: "okay"},
			Prompt: "p",
			Target: automations.TargetSpec{Session: "s"},
		},
	} {
		if _, err := automations.NewRuntime("x", entry, "", automations.Creator{Kind: "person"}, time.UTC); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTheTriggerEventsAreTheAgentEvents(t *testing.T) {
	var names []string
	for _, spec := range agents.Events {
		names = append(names, spec.Name)
	}
	if !slices.Equal(names, automations.EventNames) {
		t.Fatalf("agents.Events=%v EventNames=%v", names, automations.EventNames)
	}
	// init.lua's decoder checks the field's enum before Filter sees it.
	for _, name := range automations.EventNames {
		event := table{"on": name}
		if name == "agent.settled" {
			for _, outcome := range automations.Outcomes {
				if _, err := automations.Setting.Decode(table{"x": table{"host": "h", "event": table{"on": name, "outcome": outcome}, "prompt": "p", "target": table{"session": "s"}}}); err != nil {
					t.Errorf("outcome %s: %v", outcome, err)
				}
			}
		}
		if _, err := automations.Setting.Decode(table{"x": table{"host": "h", "event": event, "prompt": "p", "target": table{"session": "s"}}}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An effort is the agent's own word, so the recipe keeps any; the agent's
// list judges it when the run starts the agent.
func TestARecipeKeepsItsModelAndEffort(t *testing.T) {
	entry := automations.Entry{Host: "mbp", Schedule: automations.ScheduleSpec{Every: "1h"}, Prompt: "hi",
		Target: automations.TargetSpec{Session: "s", Model: "gpt-6", Effort: "ultra"}}
	automation, err := automations.NewRuntime("nudge", entry, "", automations.Creator{Kind: "person"}, time.UTC)
	if err != nil || automation.Target.Recipe.Model != "gpt-6" || automation.Target.Recipe.Effort != "ultra" {
		t.Fatalf("recipe=%+v err=%v", automation.Target.Recipe, err)
	}
}
