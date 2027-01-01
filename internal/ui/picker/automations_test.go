package picker

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// automationFake lists a runtime automation and one from init.lua on two
// hosts, the first with a run.
func automationFake(now time.Time) *fakeActions {
	return &fakeActions{
		AutomationsListed: api.AutomationList{Automations: []api.Automation{
			{Address: "mbp/nudge", Host: "mbp", Name: "nudge", Source: "runtime", Creator: api.AutomationCreator{Kind: "agent", Agent: "a3", AgentKind: "claude"},
				Schedule: &api.ScheduleSpec{Every: "30m"}, Prompt: "check the deploy", Target: &api.AutomationTarget{Session: "ops"},
				Cap: 20, Timeout: "60s", Missed: "skip", NextDue: now.Add(12 * time.Minute),
				LastRun: &api.AutomationRun{ID: "r2", Trigger: "schedule", Started: now.Add(-3 * time.Minute), Ended: now.Add(-3 * time.Minute), Outcome: "done"}},
			{Address: "box/deps", Host: "box", Name: "deps", Source: "config", Schedule: &api.ScheduleSpec{Daily: "09:00"}, Run: "function", Pause: "user"},
		}, Warnings: []string{"down: not reachable"}},
		RunsOf: map[string][]api.AutomationRun{"box/deps": {
			{ID: "r1", Trigger: "manual", Started: now.Add(-time.Hour), Ended: now.Add(-time.Hour), Outcome: "skipped", Reason: "quiet",
				Calls: []api.AutomationCall{{Fn: "list_sessions"}}},
		}},
	}
}

// openScreen presses a in normal mode and lets the listing answer.
func openScreen(t *testing.T, model Model) Model {
	t.Helper()
	model, cmd := keys(t, model, key("a"))
	return settle(t, model, cmd)
}

func TestTheAutomationsScreenListsEveryHostsAutomations(t *testing.T) {
	now := time.Now()
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, automationFake(now))
	model.width, model.height, model.now = 120, 30, func() time.Time { return now }
	model = openScreen(t, model)
	if model.core.Mode() != core.ModeAutomations {
		t.Fatalf("mode=%s", model.core.Mode())
	}
	content := plain(model.View().Content)
	for _, want := range []string{"AUTOMATIONS  /", "2 of 2 automations", "STATE", "box/deps", "⏸ paused", "daily 09:00",
		"mbp (1)", "nudge", "▶ on", "every 30m", "in 12m", "✓ program finished 3m ago", "box/deps · definition", "runs its init.lua program",
		"init.lua on box", "down: not reachable"} {
		if !strings.Contains(content, want) {
			t.Errorf("the screen lacks %q:\n%s", want, content)
		}
	}
	model, _ = keys(t, model, key("j"))
	content = plain(model.View().Content)
	for _, want := range []string{"mbp/nudge · definition", "check the deploy", "Session: ops", "Host default", "agent a3 (claude)", "cap 20 an hour"} {
		if !strings.Contains(content, want) {
			t.Errorf("nudge's detail lacks %q:\n%s", want, content)
		}
	}
	if model, _ = keys(t, model, key("a")); model.core.Mode() != core.ModeNormal || !strings.Contains(plain(model.View().Content), "web") {
		t.Fatalf("a did not go back to the sessions: mode=%s", model.core.Mode())
	}
}

func TestAutomationHeadersKeepDuplicateNamesOnTheirHosts(t *testing.T) {
	fake := automationFake(time.Now())
	fake.AutomationsListed.Automations = append(fake.AutomationsListed.Automations,
		api.Automation{Host: "box", Address: "box/nudge", Name: "nudge"},
		api.Automation{Host: "alpha", Address: "alpha/nudge", Name: "nudge"})
	deps := fake.Deps()
	deps.Self = "mbp"
	model := New(core.New(deps, api.SessionList{}, nil))
	model.core.TypeFilter(false)
	model.width, model.height = 96, 30
	model = openScreen(t, model)
	content := plain(model.View().Content)
	first, second, third := strings.Index(content, "THIS HOST · mbp (1)"), strings.Index(content, "alpha (1)"), strings.Index(content, "box (2)")
	if first < 0 || second <= first || third <= second || strings.Contains(content, "alpha/nudge") {
		t.Fatalf("expected this host first and short names:\n%s", content)
	}
	model.height = 13
	for _, address := range []string{"mbp/nudge", "alpha/nudge", "box/deps", "box/nudge"} {
		job, ok := model.selectedAutomation()
		view := plain(model.View().Content)
		if !ok || job.Address != address || !strings.Contains(view, job.Host+" (") || !strings.Contains(view, address+" · definition") {
			t.Fatalf("expected selected %s under its heading:\n%s", address, view)
		}
		model, _ = keys(t, model, key("j"))
	}
	model, cmd := keys(t, model, key(" "))
	model = settle(t, model, cmd)
	if !slices.Equal(fake.AutomationCalls, []string{"pause box/nudge"}) {
		t.Fatalf("wrong target: %v", fake.AutomationCalls)
	}
	if jobs := model.core.AutomationList("ALPHA"); len(jobs) != 1 || jobs[0].Address != "alpha/nudge" {
		t.Fatalf("host filter returned %v", jobs)
	}
}

func TestAutomationDurationOnBothDetailViews(t *testing.T) {
	now := time.Now()
	fake := automationFake(now)
	start := now.Add(-10 * time.Second)
	fake.RunsOf["box/deps"] = []api.AutomationRun{
		{Started: start, Ended: start, Outcome: api.RunSkipped},
		{Started: start, Ended: start.Add(4500 * time.Millisecond), Outcome: api.RunSkipped},
		{Started: start, Ended: start.Add(time.Second), Outcome: api.RunFailed},
		{Started: start, Ended: start.Add(time.Second), Outcome: api.RunInterrupted},
		{Started: start, Ended: start.Add(time.Second), Outcome: api.RunDone},
		{Started: start},
	}
	model := newModel(nil, fake)
	model.width, model.height, model.now = 110, 28, func() time.Time { return now }
	model = openScreen(t, model)
	for _, title := range []string{"definition", "runs"} {
		content := plain(model.View().Content)
		for _, want := range []string{"box/deps · " + title, "Automation duration · last 6 · max 10s", "2 skipped", "1 interrupted", "1 running", "1 failed", "1 program finished", "▁▁"} {
			if !strings.Contains(content, want) {
				t.Fatalf("missing %q:\n%s", want, content)
			}
		}
		model, _ = keys(t, model, key("t"))
	}
	compact := model.durationChart(fake.RunsOf["box/deps"], 80, 6)
	if len(compact) != 1 || !strings.Contains(plain(compact[0]), "max 10s") {
		t.Fatalf("short terminal: %v", compact)
	}
	if d := durationLabel(runDuration(fake.RunsOf["box/deps"][1], now)); d != "4.5s" {
		t.Fatalf("nonzero skip duration: %s", d)
	}
}

func TestTokenPlotKeepsTheStackHeightInAPartialCell(t *testing.T) {
	bar := runBar{value: 43000, output: 9000}
	if got := plain(bar.cell(4.0/80000, 2, 1)); got != "▅" {
		t.Fatalf("52k of 80k should fill 2.6 rows, got %q above the two full rows", got)
	}
}

func TestPairedAutomationPlotsInspectTheSameRun(t *testing.T) {
	now := time.Now()
	fake := automationFake(now)
	fake.RunsOf["box/deps"] = []api.AutomationRun{
		{ID: "a", Started: now, Ended: now, Outcome: api.RunDone, AgentWork: &api.AutomationWork{DurationMS: 35 * 60000, Tokens: &api.AutomationTokens{Input: 60000, Output: 12000}}},
		{ID: "b", Started: now, Ended: now, Outcome: api.RunFailed},
		{ID: "c", Started: now, Ended: now, Outcome: api.RunDone, AgentWork: &api.AutomationWork{DurationMS: 26000}},
		{ID: "d", Started: now, Ended: now, Outcome: api.RunDone, AgentWork: &api.AutomationWork{DurationMS: 0, Tokens: &api.AutomationTokens{}}},
	}
	model := newModel(nil, fake)
	model.width, model.height = 100, 30
	model = openScreen(t, model)
	check := func(wants ...string) {
		t.Helper()
		screen := plain(model.View().Content)
		for _, want := range wants {
			if !strings.Contains(screen, want) {
				t.Fatalf("missing %q:\n%s", want, screen)
			}
		}
	}
	check("40m │", "20m │", "80k │", "40k │", "0 │", "4/4", "0 tokens (0 in, 0 out)", "×", "—")
	model, _ = keys(t, model, special(tea.KeyLeft))
	check("3/4", "Agent time 26s · tokens —")
	model, _ = keys(t, model, special(tea.KeyLeft))
	check("2/4", "Agent time — · tokens —")
	model, _ = keys(t, model, special(tea.KeyLeft))
	check("1/4", "72000 tokens (60000 in, 12000 out)")
	model, _ = keys(t, model, key("t"), special(tea.KeyRight))
	check("2/4", "Agent time — · tokens —")
}

func TestTheScreensKeysPauseRunAndRemove(t *testing.T) {
	now := time.Now()
	fake := automationFake(now)
	model := newModel(nil, fake)
	model.width, model.height = 120, 30
	model = openScreen(t, model)
	model, cmd := keys(t, model, key(" "))
	model = settle(t, model, cmd)
	if !strings.Contains(model.footer, "Resumed box/deps") {
		t.Fatalf("space on a paused one: footer=%q calls=%v", model.footer, fake.AutomationCalls)
	}
	model, _ = keys(t, model, key("x"))
	if model.core.Mode() != core.ModeAutomations || !strings.Contains(model.footer, "defined in init.lua") {
		t.Fatalf("x on init.lua's: mode=%s footer=%q", model.core.Mode(), model.footer)
	}
	model, cmd = keys(t, model, key("j"), key(" "))
	model = settle(t, model, cmd)
	model, cmd = keys(t, model, key("r"))
	model = settle(t, model, cmd)
	model, _ = keys(t, model, key("x"))
	if status, _ := lastLines(t, model); model.core.Mode() != core.ModeConfirm || status != "Remove mbp/nudge? It will not run again." {
		t.Fatalf("x: mode=%s status=%q", model.core.Mode(), status)
	}
	model, cmd = keys(t, model, key("x"))
	model = settle(t, model, cmd)
	want := []string{"resume box/deps", "pause mbp/nudge", "run mbp/nudge", "remove mbp/nudge"}
	if !slices.Equal(fake.AutomationCalls, want) || !strings.Contains(model.footer, "Removed mbp/nudge") {
		t.Fatalf("calls=%v footer=%q", fake.AutomationCalls, model.footer)
	}
}

func TestTheDetailShowsRunsAndTheFilterNarrowsTheList(t *testing.T) {
	now := time.Now()
	model := newModel(nil, automationFake(now))
	model.width, model.height = 120, 30
	model = openScreen(t, model)
	model, cmd := keys(t, model, key("t"))
	model = settle(t, model, cmd)
	content := plain(model.View().Content)
	for _, want := range []string{"box/deps · runs", "⤼ skipped 1h ago · manual · quiet", "list_sessions"} {
		if !strings.Contains(content, want) {
			t.Errorf("the runs lack %q:\n%s", want, content)
		}
	}
	model, cmd = keys(t, model, key("/"), key("n"), key("u"), special(tea.KeyEscape), special(tea.KeyEscape))
	model = settle(t, model, cmd)
	content = plain(model.View().Content)
	if model.core.Mode() != core.ModeAutomations || !strings.Contains(content, "1 of 2 automations") || strings.Contains(content, "box/deps") {
		t.Fatalf("filtered on nu: mode=%s\n%s", model.core.Mode(), content)
	}
}

// A notice that automations changed lists them again while the screen is
// open, and only then.
func TestANoticeListsTheAutomationsAgain(t *testing.T) {
	fake := automationFake(time.Now())
	model := newModel(nil, fake)
	if _, cmd := model.Update(core.AutomationsChanged{Host: "box"}); cmd != nil {
		if _, loaded := cmd().(core.AutomationsLoaded); loaded {
			t.Fatal("listed while the screen is closed")
		}
	}
	model = openScreen(t, model)
	fake.AutomationsListed.Automations = fake.AutomationsListed.Automations[:1]
	updated, cmd := model.Update(core.AutomationsChanged{Host: "box"})
	model = settle(t, asModel(t, updated), cmd)
	if shown := model.shownAutomations(); len(shown) != 1 {
		t.Fatalf("shown=%v", shown)
	}
}

// Session removals in flight keep the picker open on either screen.
func TestTheAutomationsScreenCannotCloseWhileARemovalRuns(t *testing.T) {
	fake := automationFake(time.Now())
	fake.RemoveStarted, fake.RemoveRelease = make(chan string, 1), make(chan struct{})
	defer close(fake.RemoveRelease)
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, fake)
	model, removing := keys(t, model, key("x"), key("x"))
	go removing()
	<-fake.RemoveStarted
	model = openScreen(t, model)
	if _, cmd := keys(t, model, key("q")); cmd != nil {
		t.Fatal("q closed the picker with a removal running")
	}
}

func TestARemovedAutomationsNeighbourShowsItsRuns(t *testing.T) {
	fake := automationFake(time.Now())
	fake.RunsOf["mbp/nudge"] = []api.AutomationRun{{ID: "r9", Trigger: "schedule", Outcome: api.RunDone, Reason: "fine"}}
	model := newModel(nil, fake)
	model.width, model.height = 120, 30
	model = openScreen(t, model)
	model, cmd := keys(t, model, key("t"))
	model = settle(t, model, cmd)
	// box/deps, selected, goes; mbp/nudge is left.
	fake.AutomationsListed.Automations = fake.AutomationsListed.Automations[:1]
	updated, cmd := model.Update(core.AutomationsChanged{Host: "box"})
	model = settle(t, asModel(t, updated), cmd)
	if content := plain(model.View().Content); !strings.Contains(content, "mbp/nudge · runs") || !strings.Contains(content, "fine") {
		t.Fatalf("the neighbour's runs:\n%s", content)
	}
}

func TestARunsReadThatFailsSaysSo(t *testing.T) {
	fake := automationFake(time.Now())
	model := newModel(nil, fake)
	model.width, model.height = 120, 30
	model = openScreen(t, model)
	fake.AutomationErr = errors.New("box is not reachable now")
	model, cmd := keys(t, model, key("t"))
	model = settle(t, model, cmd)
	if content := plain(model.View().Content); !strings.Contains(model.footer, "read the runs of box/deps") || strings.Contains(content, "Loading…") {
		t.Fatalf("footer=%q\n%s", model.footer, content)
	}
}

func TestTheDetailPagesNoFurtherThanItsEnd(t *testing.T) {
	fake := automationFake(time.Now())
	fake.AutomationsListed.Automations[0].Prompt = strings.Repeat("check the deploy\n", 20)
	model := newModel(nil, fake)
	model.width, model.height = 120, 17
	model = openScreen(t, model)
	model, _ = keys(t, model, key("j"))
	for range model.detailEnd()/model.detailPage() + 2 {
		model, _ = keys(t, model, ctrl('d'))
	}
	end := model.auto.scroll
	if end == 0 || end != model.detailEnd() {
		t.Fatalf("scroll=%d end=%d", end, model.detailEnd())
	}
	model, _ = keys(t, model, ctrl('u'))
	if model.auto.scroll >= end && end > 0 {
		t.Fatalf("Ctrl-U from the end left scroll at %d", model.auto.scroll)
	}
}

// A second Space before the daemon's notice undoes the first.
func TestSpaceTwiceResumesWhatItPaused(t *testing.T) {
	fake := automationFake(time.Now())
	model := newModel(nil, fake)
	model = openScreen(t, model)
	model, first := keys(t, model, key("j"), key(" "))
	model, second := keys(t, model, key(" "))
	settle(t, settle(t, model, first), second)
	if want := []string{"pause mbp/nudge", "resume mbp/nudge"}; !slices.Equal(fake.AutomationCalls, want) {
		t.Fatalf("calls=%v", fake.AutomationCalls)
	}
}

// Another host's text cannot move the cursor or draw a link.
func TestAnAutomationsTextIsDrawnPrintable(t *testing.T) {
	fake := automationFake(time.Now())
	fake.AutomationsListed.Automations[0].Address = "mbp/\x1b]8;;http://x\x07nudge\r▶"
	fake.AutomationsListed.Warnings = []string{"box\x1b[2J: down"}
	model := newModel(nil, fake)
	model.width, model.height = 120, 30
	model = openScreen(t, model)
	if content := model.View().Content; strings.Contains(content, "\x1b]8") || strings.Contains(content, "\r") || strings.Contains(content, "\x1b[2J") {
		t.Fatalf("escape sequences reached the screen: %q", content)
	}
}
