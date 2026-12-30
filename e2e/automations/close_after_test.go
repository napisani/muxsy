package automations_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

// closes waits until no session named name is left, which takes the daemon's
// next look for finished sessions.
func closes(t *testing.T, s *sandbox.Sandbox, name string) {
	t.Helper()
	s.Eventually(60*time.Second, func() (bool, string) {
		found := sessionAgents(t, s, name, false)
		return len(found) == 0, fmt.Sprintf("still open: %v", found)
	})
}

// addClosing adds an automation whose runs each prompt a new session of its
// own name.
func addClosing(t *testing.T, s *sandbox.Sandbox, name, prompt string) {
	t.Helper()
	muxsy(t, s, "automation", "add", "--name", name, "--every", "1h", "--new", name, "--dir", "~", "--kind", "pi", "--close-after", "1s", prompt)
}

func TestCloseAfterClosesOnlyWhatFinishedAndNobodyKeeps(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	for name, prompt := range map[string]string{
		"failed": "[fail]", "blocked": "[slow 3s]", "pinned": "[slow 3s]", "watched": "[slow 3s]", "first": "report", "second": "report",
	} {
		addClosing(t, s, name, prompt)
	}
	for _, name := range []string{"failed", "blocked", "pinned", "watched"} {
		muxsy(t, s, "automation", "run", name)
		agent := oneAgent(t, s, name)
		switch name {
		case "blocked":
			muxsy(t, s, "session", "set", name, "remove-blocked", "could not log in")
		case "pinned":
			muxsy(t, s, "agent", "mark", agent, "pin")
		case "watched":
			tui.Attach(t, s, name)
		}
	}
	// The second starts only after a look closed the first, so a whole look
	// has passed over the ones that stay.
	for _, name := range []string{"first", "second"} {
		muxsy(t, s, "automation", "run", name)
		oneAgent(t, s, name)
		closes(t, s, name)
	}
	for _, name := range []string{"failed", "blocked", "pinned", "watched"} {
		oneAgent(t, s, name)
	}

	muxsy(t, s, "session", "set", "blocked", "remove-blocked", "")
	closes(t, s, "blocked")
}

func TestCloseAfterIsRefusedForAReusedSession(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	result := s.Muxsy("automation", "add", "--name", "deps", "--every", "1h", "--session", "deps", "--dir", "~", "--close-after", "10m", "status")
	if result.Code == 0 {
		t.Fatalf("accepted: %s", result.Stdout)
	}
}

// The configuration reference's example: one more prompt after an error, and
// close_after judges how that turn ended.
func TestAnErroredRunIsContinuedOnceByAnEventAutomation(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(`
		local continue = { recovers = "carry on", ["stays-broken"] = "[fail]" }
		automations = {
			["continue-errored"] = {
				host = muxsy_host,
				event = { on = "agent.settled", outcome = "errored" },
				run = function(occ, muxsy)
					local text = continue[occ.event.cause]
					if not text then return muxsy.skip("not opted in") end
					muxsy.prompt(occ.event.session, text)
				end,
			},
		}`)
	addClosing(t, s, "recovers", "[fail]")
	addClosing(t, s, "stays-broken", "[fail]")

	muxsy(t, s, "automation", "run", "recovers")
	done(t, s, "continue-errored", 1)
	closes(t, s, "recovers")

	muxsy(t, s, "automation", "run", "stays-broken")
	run := done(t, s, "continue-errored", 2)
	if len(run.Calls) != 1 || run.Calls[0].Send == "" {
		t.Fatalf("run=%+v", run)
	}
	if got := muxsy(t, s, "agent", "wait", "--timeout", "30s", run.Calls[0].Send); got != "reached" {
		t.Fatalf("the continuation: %q", got)
	}
	addClosing(t, s, "later", "report")
	muxsy(t, s, "automation", "run", "later")
	closes(t, s, "later")
	oneAgent(t, s, "stays-broken")
	if listed := runs(t, s, "continue-errored"); len(listed) != 2 {
		t.Fatalf("it continued again: %s", describe(listed))
	}
}
