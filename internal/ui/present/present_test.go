package present

import (
	"reflect"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestEveryAgentStateHasItsIcon(t *testing.T) {
	for agent, want := range map[api.Agent]string{
		{State: api.AgentWorking}:                              "🤖",
		{State: api.AgentAwaitingApproval}:                     "✋",
		{State: api.AgentAwaitingInput}:                        "💬",
		{State: api.AgentUnknown}:                              "❔",
		{State: api.AgentSettled, Outcome: api.OutcomeOK}:      "✅",
		{State: api.AgentSettled, Outcome: api.OutcomeAborted}: "⏹",
		{State: api.AgentSettled, Outcome: api.OutcomeErrored}: "❌",
		{State: api.AgentWorking, Restored: true}:              "❔",
		{State: api.AgentExited}:                               "",
	} {
		if got := Icon(agent); got != want {
			t.Errorf("%+v: %q, want %q", agent, got, want)
		}
	}
}

// A session's status lists each icon once, in pane order, so agents in one
// state are not repeated.
func TestStatusListsEachIconOnceInPaneOrder(t *testing.T) {
	session := api.Session{Host: api.LocalHost, Windows: []api.Window{
		{Panes: []api.Pane{{ID: "%1"}, {ID: "%2"}}},
		{Panes: []api.Pane{{ID: "%3"}}},
		{Panes: []api.Pane{{ID: "%4"}, {ID: "%5"}}},
	}}
	agents := []api.Agent{
		{Pane: "%1", State: api.AgentWorking},
		{Pane: "%2", State: api.AgentWorking},
		{Pane: "%3", State: api.AgentSettled, Outcome: api.OutcomeOK},
		{Pane: "%5", State: api.AgentWorking},
		// Another host's agent in a pane of the same id is not this session's.
		{Host: "supermicro", Pane: "%4", State: api.AgentAwaitingInput},
	}
	if got := Status(session, agents); got != "🤖 ✅" {
		t.Fatalf("status=%q", got)
	}
	remote := api.Session{Host: "supermicro", Windows: []api.Window{{Panes: []api.Pane{{ID: "%4"}}}}}
	if got := Status(remote, agents); got != "💬" {
		t.Fatalf("remote status=%q", got)
	}
}

func TestQualifiedNamesOnlyAnotherHost(t *testing.T) {
	if Qualified(api.LocalHost, "web") != "web" || Qualified("", "web") != "web" || Qualified("supermicro", "web") != "supermicro/web" {
		t.Fatal("qualified names")
	}
}

func TestByRecencyPutsTheLatestFirstAndNeverAttachedLast(t *testing.T) {
	sessions := []api.Session{{Name: "never"}, {Name: "old", LastAttached: "10"}, {Name: "new", LastAttached: "20"}, {Name: "also never"}}
	ByRecency(sessions)
	var names []string
	for _, session := range sessions {
		names = append(names, session.Name)
	}
	if want := []string{"new", "old", "never", "also never"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("order=%v", names)
	}
}

func TestPrintableKeepsLinesAndDropsEscapes(t *testing.T) {
	if got := Printable("a\tb\nc\x1b]52;c;x\x07\u009bd"); got != "a\tb\nc]52;c;xd" {
		t.Fatalf("printable=%q", got)
	}
}

// A captured screen keeps its colors and loses every escape that could act
// on the terminal drawing it.
func TestColorsKeepsOnlySGR(t *testing.T) {
	for screen, want := range map[string]string{
		"\x1b[1;38;5;196mred\x1b[0m":                 "\x1b[1;38;5;196mred\x1b[0m",
		"\x1b[38:2::1:2:3mtrue\x1b[m":                "\x1b[38:2::1:2:3mtrue\x1b[m",
		"a\x1b]0;title\x07b":                         "ab",
		"a\x1b]8;;https://x\x1b\\link\x1b]8;;\x1b\\": "alink",
		"\x1b[2J\x1b[H\x1b[?25lclear":                "clear",
		"bell\x07\rcr\x08":                           "bellcr",
		"tab\there\nnext":                            "tab here\nnext",
		"c1\u009b31mx":                               "c131mx",
		"unterminated\x1b]52;c;secret":               "unterminated",
		"cut\x1b[31":                                 "cut",
		"\x1bcreset":                                 "reset",
	} {
		if got := Colors(screen); got != want {
			t.Errorf("Colors(%q) = %q, want %q", screen, got, want)
		}
	}
}
