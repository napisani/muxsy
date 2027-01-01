package automations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// muxsy runs a muxsy command that must succeed and returns its output.
func muxsy(t *testing.T, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	result := s.Muxsy(args...)
	if result.Code != 0 {
		t.Fatalf("muxsy %s: exit %d\n%s%s", strings.Join(args, " "), result.Code, result.Stdout, result.Stderr)
	}
	return strings.TrimSpace(result.Stdout)
}

// impl starts fake in a session named impl, and waits for its first turn.
func impl(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) string {
	t.Helper()
	var started api.Spawned
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "spawn", "--json", "--name", "impl", fake.Program().Name, "hello")), &started); err != nil {
		t.Fatal(err)
	}
	if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", started.Send); got != "reached" {
		t.Fatalf("the first turn: %q", got)
	}
	return started.Agent
}

// runs are an automation's runs as the daemon reports them.
func runs(t *testing.T, s *sandbox.Sandbox, name string) []api.AutomationRun {
	t.Helper()
	var listed api.AutomationRuns
	if err := json.Unmarshal([]byte(muxsy(t, s, "automation", "runs", "--json", name)), &listed); err != nil {
		t.Fatal(err)
	}
	return listed.Runs
}

// done waits for an automation's runs to number count, the last finished,
// and returns that one.
func done(t *testing.T, s *sandbox.Sandbox, name string, count int) api.AutomationRun {
	t.Helper()
	var last api.AutomationRun
	s.Eventually(20*time.Second, func() (bool, string) {
		listed := runs(t, s, name)
		if len(listed) == 0 {
			return false, "no run"
		}
		last = listed[len(listed)-1]
		return len(listed) == count && last.Outcome != "", "runs: " + describe(listed)
	})
	return last
}

func describe(listed []api.AutomationRun) string {
	parts := make([]string, len(listed))
	for index, run := range listed {
		parts[index] = run.ID + " " + string(run.Outcome) + " " + run.Reason
	}
	return strings.Join(parts, "; ")
}

// lastReply waits until the agent's latest answer is want.
func lastReply(t *testing.T, s *sandbox.Sandbox, agent, want string) {
	t.Helper()
	s.Eventually(30*time.Second, func() (bool, string) {
		reply := strings.TrimSpace(s.Muxsy("agent", "read", "--last-reply", agent).Stdout)
		return reply == want, "last reply " + reply
	})
}

// each runs test once per agent program muxsy knows, each in a sandbox of
// its own.
func each(t *testing.T, test func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent)) {
	for _, fake := range fakes.All() {
		t.Run(fake.Program().Name, func(t *testing.T) {
			t.Parallel()
			test(t, sandbox.New(t), fake)
		})
	}
}

func TestARuntimeProgramRunByHandPromptsAnAgent(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		agent := impl(t, s, fake)
		program := filepath.Join(t.TempDir(), "ping.lua")
		source := `
			for _, found in ipairs(muxsy.agents()) do
				if found.session == "impl" and found.state ~= "settled" then return muxsy.skip("impl is busy") end
			end
			muxsy.prompt("impl", "from " .. occ.automation .. " by " .. occ.trigger)
		`
		if err := os.WriteFile(program, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		var added api.Automation
		if err := json.Unmarshal([]byte(muxsy(t, s, "automation", "add", "--json", "--name", "ping", "--every", "1h", "--run", program)), &added); err != nil {
			t.Fatal(err)
		}
		if added.Source != api.SourceRuntime || added.Creator.Kind != "person" || added.NextDue.IsZero() {
			t.Fatalf("added=%+v", added)
		}
		if listed := muxsy(t, s, "automation", "list"); !strings.Contains(listed, "/ping\tevery 1h0m0s\truns a program") {
			t.Fatalf("list:\n%s", listed)
		}
		muxsy(t, s, "automation", "run", "ping")
		run := done(t, s, "ping", 1)
		// Reads are not calls; only what the program did is recorded.
		if run.Outcome != api.RunDone || len(run.Calls) != 1 || run.Calls[0].Fn != "prompt" || run.Calls[0].Send == "" {
			t.Fatalf("run=%+v", run)
		}
		if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", run.Calls[0].Send); got != "reached" {
			t.Fatalf("the automation's prompt: %q", got)
		}
		lastReply(t, s, agent, "ok: from ping by manual")
	})
}

func TestAnEventTriggerFollowsATurnButNotTheTurnItStarted(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		agent := impl(t, s, fake)
		muxsy(t, s, "automation", "add", "--name", "again", "--on", "agent.settled", "--from-session", "impl", "--outcome", "ok", "--session", "impl", "again from {name}")
		sent := strings.Fields(muxsy(t, s, "agent", "send", agent, "go"))[0]
		if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", sent); got != "reached" {
			t.Fatalf("the person's turn: %q", got)
		}
		run := done(t, s, "again", 1)
		if run.Outcome != api.RunDone || run.Trigger != "event" {
			t.Fatalf("run=%+v", run)
		}
		lastReply(t, s, agent, "ok: again from again")
		// The turn the automation started has ended; it must not run again.
		time.Sleep(3 * time.Second)
		if listed := runs(t, s, "again"); len(listed) != 1 {
			t.Fatalf("it triggered itself: %s", describe(listed))
		}
	})
}

// A prompt a person types straight into the pane is no Send; the turn it
// starts after the automation's own is the person's, and triggers it.
func TestATurnTypedByHandAfterTheAutomationsTurnTriggersIt(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		agent := impl(t, s, fake)
		muxsy(t, s, "automation", "add", "--name", "again", "--on", "agent.settled", "--from-session", "impl", "--outcome", "ok", "--session", "impl", "again from {name}")
		sent := strings.Fields(muxsy(t, s, "agent", "send", agent, "go"))[0]
		if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", sent); got != "reached" {
			t.Fatalf("the person's send: %q", got)
		}
		run := done(t, s, "again", 1)
		if run.Outcome != api.RunDone || len(run.Calls) != 1 || run.Calls[0].Send == "" {
			t.Fatalf("automation's run: %+v", run)
		}
		// The reply can be visible before the agent's stop hook reaches the daemon.
		if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", run.Calls[0].Send); got != "reached" {
			t.Fatalf("the automation's turn: %q", got)
		}
		lastReply(t, s, agent, "ok: again from again")
		s.Tmux("send-keys", "-t", "impl", "-l", "typed by hand")
		s.Tmux("send-keys", "-t", "impl", "Enter")
		lastReply(t, s, agent, "ok: typed by hand")
		if run := done(t, s, "again", 2); run.Trigger != "event" {
			t.Fatalf("run=%+v", run)
		}
	})
}

// sessionAgents are the sessions named name, or starting with name+"-" when
// prefix, each with the ids of the live agents in its panes.
func sessionAgents(t *testing.T, s *sandbox.Sandbox, name string, prefix bool) map[string][]string {
	t.Helper()
	list, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	inPane := make(map[string]string)
	for _, agent := range list.Agents {
		if agent.State != api.AgentExited {
			inPane[agent.Pane] = agent.ID
		}
	}
	found := make(map[string][]string)
	for _, session := range list.All {
		if session.Name != name && !(prefix && strings.HasPrefix(session.Name, name+"-")) {
			continue
		}
		found[session.Name] = []string{}
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				if id, ok := inPane[pane.ID]; ok {
					found[session.Name] = append(found[session.Name], id)
				}
			}
		}
	}
	return found
}

func TestProgramWorkIncludesAllItsSpawnedTurns(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	const program = `muxsy.spawn({dir="~", kind="pi"}, "one", "first")
 muxsy.spawn({dir="~", kind="pi"}, "two", "second")`
	path := filepath.Join(t.TempDir(), "pair.lua")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	muxsy(t, s, "automation", "add", "--name", "pair", "--every", "1h", "--run", path)
	muxsy(t, s, "automation", "run", "pair")
	if run := done(t, s, "pair", 1); run.Outcome != api.RunDone {
		t.Fatalf("spawn: %+v", run)
	}
	s.Eventually(15*time.Second, func() (bool, string) {
		w := runs(t, s, "pair")[0].AgentWork
		if w == nil || w.Tokens == nil {
			return false, "waiting for the two agent turns"
		}
		return w.Tokens.Input == 200 && w.Tokens.Output == 40, fmt.Sprintf("usage: %+v", w.Tokens)
	})
}

func TestWorkerReportSurvivesEditAndRestart(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	var job api.Automation
	prompt := "digest [shell muxsy automation report --state done --ref 741 sent]"
	added := muxsy(t, s, "automation", "add", "--json", "--name", "digest", "--every", "1h", "--session", "reports", "--dir", "~", "--kind", "pi", "--expect", "receipt", prompt)
	if err := json.Unmarshal([]byte(added), &job); err != nil {
		t.Fatal(err)
	}
	runOnce(t, s, "digest", 1)
	s.Eventually(10*time.Second, func() (bool, string) {
		call := runs(t, s, "digest")[0].Calls[0]
		return call.Work != nil && call.Work.Phase == "ended" && call.Report != nil && call.Report.Ref == "741", fmt.Sprintf("work=%+v report=%+v reply=%s", call.Work, call.Report, s.Muxsy("agent", "read", "--last-reply", "reports").Stdout)
	})
	muxsy(t, s, "automation", "update", "--revision", job.Revision, "--expect", "new receipt", "digest")
	s.StopDaemon()
	var history api.AutomationRuns
	raw := muxsy(t, s, "automation", "runs", "--view", "work", "--json", "digest")
	if err := json.Unmarshal([]byte(raw), &history); err != nil || len(history.Runs) != 1 {
		t.Fatalf("history: %s %v", raw, err)
	}
	run := history.Runs[0]
	if run.Expect != "receipt" || run.Revision != job.Revision || run.Calls[0].Report == nil || run.Calls[0].Report.Ref != "741" {
		t.Fatal(raw)
	}
}

func TestWorkWaitOutlastsQuietPollsInAReusedSession(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	fake, _ := fakes.Named("pi")
	id := impl(t, s, fake)
	var job api.Automation
	added := muxsy(t, s, "automation", "add", "--json", "--name", "review", "--every", "1h", "--session", "impl", "--expect", "original", "review [ask] [shell muxsy automation report --state done reviewed]")
	if err := json.Unmarshal([]byte(added), &job); err != nil {
		t.Fatal(err)
	}
	muxsy(t, s, "automation", "run", "review")
	first := done(t, s, "review", 1)
	waitFor := func(phase string) {
		t.Helper()
		s.Eventually(15*time.Second, func() (bool, string) {
			var result api.AutomationRuns
			raw := muxsy(t, s, "automation", "runs", "--json", "--view", "work", "review")
			if err := json.Unmarshal([]byte(raw), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Runs) != 1 || result.Runs[0].ID != first.ID || result.Runs[0].Expect != "original" {
				t.Fatal(raw)
			}
			c := result.Runs[0].Calls[0]
			matched := c.Work != nil && c.Work.ObservedWait && c.Work.Agent == id && strings.HasPrefix(c.Work.Phase, phase)
			if phase == "ended" {
				matched = matched && c.Report != nil && c.Report.Summary == "reviewed"
			}
			return matched, raw
		})
	}
	waitFor("waiting_")
	muxsy(t, s, "automation", "pause", "review")
	for range 25 {
		muxsy(t, s, "automation", "run", "review")
	}
	if recent := runs(t, s, "review"); len(recent) != 20 || recent[0].Outcome != api.RunSkipped {
		t.Fatalf("recent: %s", describe(recent))
	}
	muxsy(t, s, "automation", "update", "--revision", job.Revision, "--expect", "future", "review")
	s.StopDaemon()
	waitFor("waiting_")
	s.Tmux("send-keys", "-t", "impl", "Enter")
	waitFor("ended")
	sent := strings.Fields(muxsy(t, s, "agent", "send", id, "other [shell muxsy automation report --state done unrelated]"))[0]
	muxsy(t, s, "agent", "wait", "--timeout", "20s", sent)
	if reply := muxsy(t, s, "agent", "read", "--last-reply", id); !strings.Contains(reply, "no unambiguous active local automation turn") {
		t.Fatalf("later report: %s", reply)
	}
	waitFor("ended")
}

func TestAgentWorkSurvivesTheNextPromptAndRestart(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	muxsy(t, s, "automation", "add", "--name", "report", "--every", "1h", "--session", "report", "--dir", "~", "--kind", "pi", "measure me")
	runOnce(t, s, "report", 1)
	var first api.AutomationWork
	s.Eventually(15*time.Second, func() (bool, string) {
		r := runs(t, s, "report")[0]
		if r.AgentWork == nil || r.AgentWork.Tokens == nil {
			return false, fmt.Sprintf("waiting for turn: %+v", r)
		}
		first = *r.AgentWork
		return first.Tokens.Input == 100 && first.Tokens.Output == 20, fmt.Sprintf("usage: %+v", first.Tokens)
	})
	runOnce(t, s, "report", 2)
	s.Eventually(15*time.Second, func() (bool, string) {
		r := runs(t, s, "report")[1]
		return r.AgentWork != nil && r.AgentWork.Tokens != nil, "waiting for a second turn"
	})
	s.StopDaemon()
	listed := runs(t, s, "report")
	got := listed[0].AgentWork
	if got == nil || got.Tokens == nil || *got.Tokens != *first.Tokens || got.DurationMS != first.DurationMS || listed[1].AgentWork == nil {
		t.Fatalf("restored work: %+v", listed)
	}
}

// runOnce runs the automation by hand, waits for run number count to finish
// and for its prompt's turn, and returns the run.
func runOnce(t *testing.T, s *sandbox.Sandbox, name string, count int) api.AutomationRun {
	t.Helper()
	muxsy(t, s, "automation", "run", name)
	run := done(t, s, name, count)
	if run.Outcome != api.RunDone || len(run.Calls) != 1 || run.Calls[0].Send == "" {
		t.Fatalf("run %d: %+v", count, run)
	}
	if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", run.Calls[0].Send); got != "reached" {
		t.Fatalf("run %d's prompt: %q", count, got)
	}
	return run
}

// oneAgent waits until the session named name holds exactly one live agent,
// and no other session of that name exists, and returns the agent.
func oneAgent(t *testing.T, s *sandbox.Sandbox, name string) string {
	t.Helper()
	var agent string
	s.Eventually(20*time.Second, func() (bool, string) {
		found := sessionAgents(t, s, name, false)
		if len(found) != 1 || len(found[name]) != 1 {
			return false, fmt.Sprintf("sessions: %v", found)
		}
		agent = found[name][0]
		return true, ""
	})
	return agent
}

func TestRecoveringAnAutomationLaunchDoesNotRepeatTheRun(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	config, repair := s.FailLaunch("pi")
	s.WriteConfig(config)
	muxsy(t, s, "automation", "add", "--name", "deps", "--every", "1h", "--session", "deps", "--dir", "~", "--kind", "pi", "status from {name}")
	muxsy(t, s, "automation", "run", "deps")
	first := done(t, s, "deps", 1)
	if len(first.Calls) != 1 || first.Calls[0].Send == "" {
		t.Fatalf("first run: %+v", first)
	}
	client := s.Client()
	ctx := t.Context()
	p := s.FailedLaunch("deps", api.LaunchFailure{Startup: true, Resend: true})
	repair()
	result, err := client.RecoverPane(ctx, p)
	if err != nil || result.Send == "" || result.Send == first.Calls[0].Send {
		t.Fatalf("recovery: %+v, %v", result, err)
	}
	lastReply(t, s, result.Run, "ok: status from deps")
	if got := runs(t, s, "deps"); len(got) != 1 || got[0].Calls[0].Send != first.Calls[0].Send {
		t.Fatalf("runs: %+v", got)
	}
}

func TestARecurringAutomationStartsItsSessionOnceAndReusesIt(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		muxsy(t, s, "automation", "add", "--name", "deps", "--every", "1h",
			"--session", "deps", "--dir", "~", "--kind", fake.Program().Name, "status from {name}")
		if found := sessionAgents(t, s, "deps", false); len(found) != 0 {
			t.Fatalf("the session exists before any run: %v", found)
		}
		first := runOnce(t, s, "deps", 1)
		agent := oneAgent(t, s, "deps")
		lastReply(t, s, agent, "ok: status from deps")
		second := runOnce(t, s, "deps", 2)
		if again := oneAgent(t, s, "deps"); again != agent {
			t.Fatalf("the second run started agent %s, not reusing %s", again, agent)
		}
		if first.Calls[0].Send == second.Calls[0].Send {
			t.Fatalf("both runs report send %s", first.Calls[0].Send)
		}
	})
}

func TestARecurringAutomationStartsAnAgentInItsSessionWhenItHasNone(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		s.NewSession("deps")
		muxsy(t, s, "automation", "add", "--name", "deps", "--every", "1h",
			"--session", "deps", "--dir", "~", "--kind", fake.Program().Name, "status from {name}")
		runOnce(t, s, "deps", 1)
		agent := oneAgent(t, s, "deps")
		runOnce(t, s, "deps", 2)
		if again := oneAgent(t, s, "deps"); again != agent {
			t.Fatalf("the second run started agent %s, not reusing %s", again, agent)
		}
		lastReply(t, s, agent, "ok: status from deps")
	})
}

func TestARecurringAutomationPromptsTheAgentAlreadyInItsSession(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		existing := impl(t, s, fake)
		muxsy(t, s, "automation", "add", "--name", "nudge", "--every", "1h",
			"--session", "impl", "--dir", "~", "--kind", fake.Program().Name, "nudge {name}")
		for count := 1; count <= 2; count++ {
			runOnce(t, s, "nudge", count)
			if agent := oneAgent(t, s, "impl"); agent != existing {
				t.Fatalf("run %d prompted agent %s, not the session's %s", count, agent, existing)
			}
		}
		lastReply(t, s, existing, "ok: nudge nudge")
	})
}

func TestAnAutomationWithANewTargetStartsASessionPerRun(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, s *sandbox.Sandbox, fake agents.Agent) {
		muxsy(t, s, "automation", "add", "--name", "review", "--every", "1h",
			"--new", "review", "--dir", "~", "--kind", fake.Program().Name, "review pass")
		runOnce(t, s, "review", 1)
		runOnce(t, s, "review", 2)
		s.Eventually(20*time.Second, func() (bool, string) {
			found := sessionAgents(t, s, "review", true)
			distinct := make(map[string]bool)
			for _, ids := range found {
				if len(ids) != 1 {
					return false, fmt.Sprintf("sessions: %v", found)
				}
				distinct[ids[0]] = true
			}
			return len(found) == 2 && len(distinct) == 2, fmt.Sprintf("sessions: %v", found)
		})
	})
}
