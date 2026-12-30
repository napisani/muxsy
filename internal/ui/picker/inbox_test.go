package picker

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/facets/facetstest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

var inboxNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// inboxList is web, whose claude asks; db, whose claude finished; jobs,
// whose claude is snoozed; and notes, which runs none.
func inboxList() api.SessionList {
	attend := func(row Row, pane string, state api.AgentState, outcome api.AgentOutcome, status api.AttentionStatus, reason api.AttentionReason, age time.Duration) (Row, api.Agent) {
		row, agent := withAgent(row, pane, state, outcome)
		agent.Kind = "claude"
		agent.Attention = &api.Attention{Status: status, Reason: reason, ReturnedAt: inboxNow.Add(-age)}
		if status == api.AttentionSnoozed {
			agent.Attention.SnoozedUntil = inboxNow.Add(time.Hour)
		}
		return row, agent
	}
	web, asks := attend(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentAwaitingApproval, "", api.AttentionNeedsYou, api.ReasonAsking, 5*time.Minute)
	db, done := attend(Row{Host: api.LocalHost, ID: "$2", Name: "db"}, "%2", api.AgentSettled, api.OutcomeOK, api.AttentionUnread, api.ReasonFinished, 3*time.Hour)
	jobs, later := attend(Row{Host: api.LocalHost, ID: "$3", Name: "jobs"}, "%3", api.AgentSettled, api.OutcomeOK, api.AttentionSnoozed, api.ReasonFinished, time.Hour)
	return api.SessionList{
		All:    []Row{web, db, jobs, {Host: api.LocalHost, ID: "$4", Name: "notes"}},
		Agents: []api.Agent{asks, done, later},
	}
}

func openInbox(t *testing.T, fake *fakeActions) Model {
	t.Helper()
	model := newModelFromSnapshot(inboxList(), fake)
	model.now = func() time.Time { return inboxNow }
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"))
	return model
}

func TestCapitalIOpensTheInboxWithWhatNeedsYouFirstAndIAgainClosesIt(t *testing.T) {
	model := openInbox(t, &fakeActions{})
	content := plain(model.View().Content)
	for _, want := range []string{"muxsy · Inbox", "1 need you", "1 unread", "NEEDS YOU (1)", "UNREAD (1)", "claude a%1", "web", "waiting for approval · 5m",
		"claude a%2", "db", "finished · 3h", "1 snoozed or settled folded away"} {
		if !strings.Contains(content, want) {
			t.Fatalf("the inbox misses %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "jobs") || strings.Contains(content, "notes") {
		t.Fatalf("the inbox lists a snoozed agent, or a session with none:\n%s", content)
	}
	if strings.Index(content, "web") > strings.Index(content, "db") {
		t.Fatalf("an agent that needs you is not first:\n%s", content)
	}
	if status, keyLine := lastLines(t, model); status != "" || !strings.HasPrefix(keyLine, "S switch") {
		t.Fatalf("status=%q keys=%q", status, keyLine)
	}
	model, _ = keys(t, model, key("I"))
	if content := plain(model.View().Content); strings.Contains(content, "Inbox") || !strings.Contains(content, "notes") {
		t.Fatalf("I did not bring the sessions back:\n%s", content)
	}
}

func TestCapitalPReturnsFromInboxToSessionsInsteadOfEscape(t *testing.T) {
	model := openInbox(t, &fakeActions{})
	model, _ = keys(t, model, key("P"))
	if model.core.Screen() != core.ScreenSessions || model.core.Mode() != core.ModeNormal {
		t.Fatalf("P left the picker on screen %v in %s mode", model.core.Screen(), model.core.Mode())
	}
	model, _ = keys(t, model, key("I"), special(tea.KeyEscape))
	if model.core.Screen() != core.ScreenInbox {
		t.Fatal("Escape left the inbox")
	}
}

func TestInboxFuzzyFilterKeepsItsQueryAndUsesInboxCommandsAfterEnter(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, _ = keys(t, model, key("/"), key("W"), key("B"))
	if rows := model.inboxRows(); len(rows) != 1 || rows[0].Agent.ID != "a%1" {
		t.Fatalf("WB did not find only web: %+v", rows)
	}
	model, cmd := keys(t, model, special(tea.KeyEnter))
	model = settle(t, model, cmd)
	if model.core.Mode() != core.ModeInbox || len(fake.Switched) != 0 {
		t.Fatalf("Enter left mode %s and switched %v", model.core.Mode(), fake.Switched)
	}
	model, _ = keys(t, model, key("P"))
	if model.core.Screen() != core.ScreenSessions || model.query != "" {
		t.Fatalf("Inbox filter leaked into Sessions: query %q", model.query)
	}
	model, _ = keys(t, model, key("I"), key("/"), key("x"))
	if content := plain(model.View().Content); !strings.Contains(content, "No agents match") {
		t.Fatalf("no empty search result:\n%s", content)
	}
	model, _ = keys(t, model, special(tea.KeyBackspace), special(tea.KeyEscape))
	if rows := model.inboxRows(); model.core.Mode() != core.ModeInbox || len(rows) != 1 || rows[0].Agent.ID != "a%1" {
		t.Fatalf("Backspace and Escape did not keep just web: mode %s, rows %+v", model.core.Mode(), rows)
	}
}

func TestInboxCategoryGroupingKeepsTheSelectionAndMovesInDisplayOrder(t *testing.T) {
	list := inboxList()
	list.Categories = []string{"Work", "Reviews"}
	list.All[0].Category = "Reviews"
	list.Agents[1].Attention.Status = api.AttentionNeedsYou
	list.Agents[0].Attention.ReturnedAt = list.Agents[1].Attention.ReturnedAt.Add(time.Minute)
	fake := &fakeActions{}
	model := newModelFromSnapshot(facetstest.List(list), fake)
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"))
	if model.inbox.selected != "a%1" {
		t.Fatalf("initial selection is %q, want the latest to return", model.inbox.selected)
	}
	model, cmd := keys(t, model, key("b"))
	model = settle(t, model, cmd)
	if model.inbox.selected != "a%1" || model.inbox.cursor != 1 {
		t.Fatalf("selection changed: %q at %d", model.inbox.selected, model.inbox.cursor)
	}
	content := plain(model.View().Content)
	work, reviews := strings.Index(content, "Work"), strings.Index(content, "Reviews")
	if work < 0 || reviews < work {
		t.Fatalf("category headings not in configured order:\n%s", content)
	}
	model, _ = keys(t, model, key("k"))
	if model.inbox.selected != "a%2" {
		t.Fatalf("k did not move to the agent above: %q", model.inbox.selected)
	}
	model, _ = keys(t, model, key("/"), key("W"), key("B"), special(tea.KeyEnter))
	content = plain(model.View().Content)
	if strings.Contains(content, "Work") || !strings.Contains(content, "Reviews") {
		t.Fatalf("the filter left an empty category or lost its match:\n%s", content)
	}
	if writes := fake.Writes(core.SettingInboxGroup); len(writes) != 1 || writes[0] != "category" {
		t.Fatalf("grouping was not remembered: %v", writes)
	}
}

func TestTheInboxFoldsSnoozedAndSettledAgentsUntilAskedFor(t *testing.T) {
	model := openInbox(t, &fakeActions{})
	model, _ = keys(t, model, key("H"))
	content := plain(model.View().Content)
	for _, want := range []string{"SNOOZED (1)", "jobs", "snoozed until"} {
		if !strings.Contains(content, want) {
			t.Fatalf("with the folded agents shown, the inbox misses %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "folded away") {
		t.Fatalf("the note stayed:\n%s", content)
	}
	model, _ = keys(t, model, key("H"))
	if strings.Contains(plain(model.View().Content), "jobs") {
		t.Fatal("H did not fold them again")
	}
}

func TestTheInboxIgnoresEnterAndSwitchesToTheAgentsWindowWithCapitalS(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, _ = keys(t, model, key("j"))
	if model.inbox.selected != "a%2" {
		t.Fatalf("selected %q", model.inbox.selected)
	}
	model, cmd := keys(t, model, special(tea.KeyEnter))
	model = settle(t, model, cmd)
	if model.core.Mode() != core.ModeInbox || model.inbox.selected != "a%2" || model.core.Busy() || len(fake.Switched) != 0 || len(fake.Marks) != 0 {
		t.Fatalf("Enter changed the inbox: mode=%s selected=%s switched=%v marks=%v", model.core.Mode(), model.inbox.selected, fake.Switched, fake.Marks)
	}
	model, cmd = keys(t, model, key("S"))
	model = settle(t, model, cmd)
	if fake.LastSwitch() != local("$2") || len(fake.Windows) != 1 || fake.Windows[0] != "@%2" {
		t.Fatalf("switched=%v windows=%v", fake.Switched, fake.Windows)
	}
	if !model.core.Busy() {
		t.Fatal("a successful switch leaves the operation set for the picker to close")
	}
}

func TestTheInboxMarksTheSelectedAgentAndSaysSo(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, cmd := keys(t, model, key("e"))
	model = settle(t, model, cmd)
	if len(fake.Marks) != 1 || fake.Marks[0].Agent != "a%1" || fake.Marks[0].Action != api.MarkSeen || !fake.Marks[0].Through.Equal(inboxNow.Add(-5*time.Minute)) {
		t.Fatalf("marks=%+v", fake.Marks)
	}
	if model.footer != "Marked seen: a%1" {
		t.Fatalf("footer=%q", model.footer)
	}
	for key_, want := range map[string]api.MarkAction{"d": api.MarkSettle, "z": api.MarkSnooze, "p": api.MarkPin} {
		fake.Marks = nil
		model, cmd = keys(t, model, key(key_))
		model = settle(t, model, cmd)
		if len(fake.Marks) != 1 || fake.Marks[0].Action != want {
			t.Errorf("%s: marks=%+v", key_, fake.Marks)
		}
	}
}

func TestBulkKeysUseTheInboxFilterAndDoNotToggleFoldedAgents(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, cmd := keys(t, model, key("H"), key("/"), key("w"), special(tea.KeyEscape), key("E"))
	model = settle(t, model, cmd)
	if len(fake.Marks) != 0 || model.footer != "No matching agents to mark" {
		t.Fatalf("filtered to a question: marks=%+v footer=%s", fake.Marks, model.footer)
	}
	model, cmd = keys(t, model, key("/"), special(tea.KeyBackspace), special(tea.KeyEscape), key("D"))
	model = settle(t, model, cmd)
	if len(fake.Marks) != 1 || fake.Marks[0].Action != api.MarkSettle || fake.Marks[0].Agent != "a%2" || model.footer != "Settled: 1" {
		t.Fatalf("marks=%+v footer=%s", fake.Marks, model.footer)
	}
}

func TestBulkSeenFinishesTheQueueAfterFailures(t *testing.T) {
	list := inboxList()
	for index := range 6 {
		agent := list.Agents[1]
		agent.ID = fmt.Sprintf("extra%d", index)
		list.Agents = append(list.Agents, agent)
	}
	fake := &fakeActions{MarkErr: api.ErrAgentCaller}
	model := newModelFromSnapshot(list, fake)
	model, cmd := keys(t, model, key("I"), key("E"))
	model = settle(t, model, cmd)
	if len(fake.Marks) != 7 || model.footer != "Marked seen: 0 · 7 failed" || model.footerTone != footerWarning {
		t.Fatalf("marks=%+v footer=%s", fake.Marks, model.footer)
	}
}

func TestAMarkTheDaemonRefusesIsShownAsAnError(t *testing.T) {
	model := openInbox(t, &fakeActions{MarkErr: api.ErrAgentCaller})
	model, cmd := keys(t, model, key("p"))
	model = settle(t, model, cmd)
	if model.footerTone != footerError || !strings.Contains(model.footer, "a%1") {
		t.Fatalf("footer=%q tone=%d", model.footer, model.footerTone)
	}
}

func TestAnAgentFromAnOlderHostCannotBeMarked(t *testing.T) {
	list := inboxList()
	list.Agents[0].Attention = nil
	model := newModelFromSnapshot(list, &fakeActions{})
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"), key("p"))
	if model.footerTone != footerWarning || !strings.Contains(model.footer, "too old") {
		t.Fatalf("footer=%q tone=%d", model.footer, model.footerTone)
	}
}

func TestReplyingInTheInboxGoesToTheSelectedAgentAndTheListStaysTheInbox(t *testing.T) {
	list := inboxList()
	list.Agents[1].State = api.AgentSettled
	fake := &fakeActions{Delivered: api.Send{State: api.SendSubmitted}}
	model := newModelFromSnapshot(list, fake)
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"), key("j"), key("r"), key("g"), key("o"))
	content := plain(model.View().Content)
	if !strings.Contains(content, "Reply to claude in db") || !strings.Contains(content, "go▌") || !strings.Contains(content, "NEEDS YOU") {
		t.Fatalf("the reply bar, or the inbox under it, is missing:\n%s", content)
	}
	// The arrows move the inbox's selection while the reply is open.
	model, _ = keys(t, model, special(tea.KeyUp))
	if model.inbox.selected != "a%1" || !strings.Contains(plain(model.View().Content), "Reply to claude in web") {
		t.Fatalf("selected %q:\n%s", model.inbox.selected, plain(model.View().Content))
	}
}

func TestAnEmptyInboxSaysNothingNeedsYou(t *testing.T) {
	model := newModelFromSnapshot(api.SessionList{All: []Row{{Host: api.LocalHost, ID: "$1", Name: "notes"}}}, &fakeActions{})
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"))
	content := plain(model.View().Content)
	if !strings.Contains(content, "Nothing needs you") || !strings.Contains(content, "No agent needs you") {
		t.Fatalf("empty inbox:\n%s", content)
	}
	// Keys with nothing selected do nothing.
	model, cmd := keys(t, model, key("e"), special(tea.KeyEnter), key("S"), key("j"))
	if cmd != nil || model.footer != "" {
		t.Fatalf("a key on an empty inbox did something: footer=%q", model.footer)
	}
}

func TestTheInboxFollowsTheListAsAgentsChange(t *testing.T) {
	model := openInbox(t, &fakeActions{})
	model, _ = keys(t, model, key("j"))
	list := inboxList()
	// The finished agent was marked seen elsewhere: it goes idle and drops
	// to the end, and the selection stays on it.
	list.Agents[1].Attention = &api.Attention{Status: api.AttentionIdle, ReturnedAt: inboxNow.Add(-3 * time.Hour)}
	updated, _ := model.Update(core.SnapshotChanged{Current: facetstest.List(list)})
	model = asModel(t, updated)
	if model.inbox.selected != "a%2" {
		t.Fatalf("the selection left its agent: %q", model.inbox.selected)
	}
	if content := plain(model.View().Content); !strings.Contains(content, "IDLE (1)") {
		t.Fatalf("the agent did not move to idle:\n%s", content)
	}
}

func TestTheInboxIsInTheHelp(t *testing.T) {
	model := openInbox(t, &fakeActions{})
	model.height = 130
	model, _ = keys(t, model, key("?"))
	content := plain(model.View().Content)
	for _, want := range []string{"Inbox", "mark seen", "snooze", "settle"} {
		if want == "mark seen" {
			want = "seen"
		}
		if !strings.Contains(content, want) {
			t.Fatalf("help misses %q:\n%s", want, content)
		}
	}
}

func TestTheKeyLineFollowsTheModeWhileRepyingOrAnsweringInTheInbox(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, _ = keys(t, model, key("j"), key("r"))
	_, keyLine := lastLines(t, model)
	if !strings.HasPrefix(keyLine, "⏎ send") || strings.Contains(keyLine, "e seen") {
		t.Fatalf("the reply's keys are not shown: %q", keyLine)
	}
}

func TestAnEmptyInboxWithFoldedAgentsFillsTheScreenExactly(t *testing.T) {
	list := inboxList()
	// Everything left is snoozed, so the inbox is empty and a note says why.
	for index := range list.Agents {
		list.Agents[index].Attention = &api.Attention{Status: api.AttentionSnoozed, SnoozedUntil: inboxNow.Add(time.Hour), ReturnedAt: inboxNow}
	}
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}}
	model := newModelFromSnapshot(list, fake)
	model.width, model.height = 100, 30
	model, _ = keys(t, model, key("I"))
	content := plain(model.View().Content)
	if lines := strings.Split(content, "\n"); len(lines) != model.height {
		t.Fatalf("the view is %d lines tall, want %d:\n%s", len(lines), model.height, content)
	}
	if !strings.Contains(content, "Nothing needs you") || !strings.Contains(content, "3 snoozed or settled folded away") {
		t.Fatalf("content:\n%s", content)
	}
}

// longInbox is n agents across the four groups, each in a session of its own.
func longInbox(n int) api.SessionList {
	var list api.SessionList
	statuses := []api.AttentionStatus{api.AttentionNeedsYou, api.AttentionUnread, api.AttentionUnread, api.AttentionWorking, api.AttentionIdle}
	for index := range n {
		row, agent := withAgent(Row{Host: api.LocalHost, ID: fmt.Sprintf("$%d", index+1), Name: fmt.Sprintf("session-%02d", index+1)}, fmt.Sprintf("%%%d", index+1), api.AgentSettled, api.OutcomeOK)
		agent.Kind = "claude"
		agent.Attention = &api.Attention{Status: statuses[index%len(statuses)], ReturnedAt: inboxNow.Add(-time.Duration(index) * time.Minute)}
		list.All, list.Agents = append(list.All, row), append(list.Agents, agent)
	}
	return list
}

// visibleRowOf is the line of the view that shows the agent, or "".
func visibleRowOf(content, address string) string {
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, "claude "+address+" ") || strings.HasSuffix(strings.TrimSpace(line), "claude "+address) {
			return line
		}
	}
	return ""
}

func TestALongInboxScrollsToTheSelectionResizesAndKeepsItsHeadings(t *testing.T) {
	model := newModelFromSnapshot(longInbox(40), &fakeActions{})
	model.now = func() time.Time { return inboxNow }
	model.width, model.height = 100, 22
	model, _ = keys(t, model, key("I"))
	view := func() string {
		content := plain(model.View().Content)
		if lines := strings.Split(content, "\n"); len(lines) != model.height {
			t.Fatalf("the view is %d lines tall, want %d:\n%s", len(lines), model.height, content)
		}
		return content
	}
	if content := view(); !strings.Contains(content, "NEEDS YOU (8)") || strings.Contains(content, "IDLE") {
		t.Fatalf("the first page:\n%s", content)
	}
	// Down through every row: the selection is always on screen, marked.
	for range 39 {
		model, _ = keys(t, model, key("j"))
		if line := visibleRowOf(view(), model.inbox.selected); !strings.HasPrefix(line, "▌") {
			t.Fatalf("the selected %s is not shown marked:\n%s", model.inbox.selected, view())
		}
	}
	if content := view(); !strings.Contains(content, "IDLE (8)") {
		t.Fatalf("the last page lacks its group's heading:\n%s", content)
	}
	// A smaller terminal keeps the selection in view, and a taller one shows more.
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	model = asModel(t, updated)
	if line := visibleRowOf(view(), model.inbox.selected); !strings.HasPrefix(line, "▌") {
		t.Fatalf("after shrinking, the selected %s is gone:\n%s", model.inbox.selected, view())
	}
	updated, _ = model.Update(tea.WindowSizeMsg{Width: 100, Height: 60})
	model = asModel(t, updated)
	if content := view(); !strings.Contains(content, "NEEDS YOU (8)") || !strings.Contains(content, "IDLE (8)") {
		t.Fatalf("a tall terminal shows every group:\n%s", content)
	}
	// Back to the top, as g does.
	model, _ = keys(t, model, key("g"))
	if model.inbox.selected != "a%1" || model.inbox.offset != 0 {
		t.Fatalf("selected %q offset %d", model.inbox.selected, model.inbox.offset)
	}
}

func TestAPressWhileAMarkIsPendingIsRefusedWithAWarning(t *testing.T) {
	fake := &fakeActions{}
	model := openInbox(t, fake)
	model, _ = keys(t, model, key("p"))
	model, _ = keys(t, model, key("p"))
	if model.footerTone != footerWarning || !strings.Contains(model.footer, "Still marking") {
		t.Fatalf("footer=%q tone=%d", model.footer, model.footerTone)
	}
}

func TestAWarningAfterARemoteOpenLeavesThePickerOpen(t *testing.T) {
	row, agent := withAgent(Row{Host: "beta", ID: "$1", Name: "db"}, "%1", api.AgentSettled, api.OutcomeOK)
	agent.Host, agent.Kind = "beta", "claude"
	agent.Attention = &api.Attention{Status: api.AttentionUnread, ReturnedAt: inboxNow}
	fake := &fakeActions{MarkErr: api.ErrUnreachable}
	model := newModelFromSnapshot(api.SessionList{All: []Row{row}, Agents: []api.Agent{agent}}, fake)
	model.width, model.height = 110, 30
	model, _ = keys(t, model, key("I"))
	model, cmd := keys(t, model, key("S"))
	model = settle(t, model, cmd)
	if fake.LastSwitch() != (api.SessionRef{Host: "beta", ID: "$1"}) {
		t.Fatalf("switched=%v", fake.Switched)
	}
	if model.core.Busy() || model.footerTone != footerWarning || !strings.Contains(model.footer, "could not mark beta/a%1 seen") {
		t.Fatalf("busy=%v footer=%q tone=%d", model.core.Busy(), model.footer, model.footerTone)
	}
}

// With the preview shown, the list takes up to two thirds of the popup: eleven
// agents in three groups all show at 30 lines, where half would cut the last.
func TestAnInboxOfElevenAgentsShowsEveryRowAlongsideThePreview(t *testing.T) {
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}}
	model := newModelFromSnapshot(longInbox(11), fake)
	model.now = func() time.Time { return inboxNow }
	model.width, model.height = 120, 30
	model, _ = keys(t, model, key("I"))
	content := plain(model.View().Content)
	for index := 1; index <= 11; index++ {
		if visibleRowOf(content, fmt.Sprintf("a%%%d", index)) == "" {
			t.Fatalf("agent a%%%d is not listed:\n%s", index, content)
		}
	}
	if !strings.Contains(content, "╭─") || strings.Contains(content, "more") {
		t.Fatalf("the preview is missing, or the list claims rows below it:\n%s", content)
	}
}

// A list longer than its page says how many agents are above and below.
func TestALongInboxSaysHowManyAgentsAreAboveAndBelow(t *testing.T) {
	model := newModelFromSnapshot(longInbox(40), &fakeActions{})
	model.width, model.height = 100, 22
	model, _ = keys(t, model, key("I"))
	first := strings.Split(plain(model.View().Content), "\n")[1]
	if !strings.Contains(first, "↓") || !strings.Contains(first, "more") || strings.Contains(first, "↑") {
		t.Fatalf("at the top: %q", first)
	}
	model, _ = keys(t, model, key("G"))
	last := strings.Split(plain(model.View().Content), "\n")[1]
	if !strings.Contains(last, "↑") || !strings.Contains(last, "above") || strings.Contains(last, "↓") {
		t.Fatalf("at the bottom: %q", last)
	}
	short := newModelFromSnapshot(longInbox(3), &fakeActions{})
	short.width, short.height = 100, 30
	short, _ = keys(t, short, key("I"))
	if line := strings.Split(plain(short.View().Content), "\n")[1]; strings.ContainsAny(line, "↑↓") {
		t.Fatalf("a list that fits claims more: %q", line)
	}
}

// Beside the preview on the narrowest such popup, the session column gives
// way so each row still says what its agent needs.
func TestTheInboxBesideThePreviewKeepsWhatEachAgentNeeds(t *testing.T) {
	fake := &fakeActions{Remembered: map[string]string{core.SettingPreview: "on"}}
	list := longInbox(1)
	list.All[0].Name = "a-session-with-a-long-descriptive-name"
	list.Agents[0].State, list.Agents[0].Attention.Reason = api.AgentAwaitingApproval, api.ReasonAsking
	model := newModelFromSnapshot(list, fake)
	model.now = func() time.Time { return inboxNow }
	model.width, model.height = besideWidth, 30
	model, _ = keys(t, model, key("I"))
	content := plain(model.View().Content)
	row := visibleRowOf(content, "a%1")
	if !strings.Contains(row, "a-session…  waiting for") || !strings.Contains(row, "│") {
		t.Fatalf("the row beside the preview does not separate the session and status: %q\n%s", row, content)
	}
}

func TestTheSelectedAgentsReplyIsReadToCopy(t *testing.T) {
	fake := &fakeActions{Replies: map[string]string{"a%1": "Which one?"}}
	model := openInbox(t, fake)
	model, cmd := keys(t, model, key("y"))
	updated, copied := model.Update(cmd())
	if model = asModel(t, updated); !strings.Contains(model.footer, "Copied the last reply") || copied == nil {
		t.Fatalf("footer=%q", model.footer)
	}
	// An agent that has not answered leaves the clipboard alone.
	model, cmd = keys(t, model, key("j"), key("y"))
	updated, _ = model.Update(cmd())
	if model = asModel(t, updated); !strings.Contains(model.footer, "no reply yet") {
		t.Fatalf("footer=%q", model.footer)
	}
}
