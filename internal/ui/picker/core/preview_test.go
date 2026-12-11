package core_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

// windowed is a Session of the named windows, the last one shown.
func windowed(id, name string, windows ...string) api.Session {
	session := local(id, name)
	for index, window := range windows {
		session.Windows = append(session.Windows, api.Window{ID: window, Index: index, Name: window, Active: index == len(windows)-1})
	}
	return session
}

func keys(entries []core.Entry) []string {
	var listed []string
	for _, entry := range entries {
		key := entry.Key()
		listed = append(listed, key.Ref.ID+key.Window)
	}
	return listed
}

func TestWindowsAreListedOnlyUnderAnUnfoldedSessionOfSeveral(t *testing.T) {
	web, solo := windowed("$1", "web", "@1", "@2"), windowed("$2", "solo", "@3")
	c := open(&coretest.Fake{}, web, solo)
	rows := []api.Session{web, solo}
	if got := keys(c.Entries(rows)); !slices.Equal(got, []string{"$1", "$2"}) {
		t.Fatalf("folded: %v", got)
	}
	c.ToggleWindows(web)
	c.ToggleWindows(solo)
	entries := c.Entries(rows)
	if got := keys(entries); !slices.Equal(got, []string{"$1", "$1@1", "$1@2", "$2"}) || !entries[2].Last || entries[1].Last {
		t.Fatalf("unfolded: %v", got)
	}
	c.ToggleAllWindows(rows)
	if got := keys(c.Entries(rows)); !slices.Equal(got, []string{"$1", "$2"}) {
		t.Fatalf("all folded: %v", got)
	}
	c.ToggleAllWindows(rows)
	if got := keys(c.Entries(rows)); !slices.Equal(got, []string{"$1", "$1@1", "$1@2", "$2"}) {
		t.Fatalf("all unfolded: %v", got)
	}
}

func TestAWindowRowSwitchesToItsWindow(t *testing.T) {
	fake := &coretest.Fake{}
	web := windowed("$1", "web", "@1", "@2")
	c := open(fake, web)
	c.ToggleWindows(web)
	c.Switch(c.Entries([]api.Session{web})[1])()
	if fake.LastSwitch().ID != "$1" || !slices.Equal(fake.Windows, []string{"@1"}) {
		t.Fatalf("switched=%v windows=%v", fake.Switched, fake.Windows)
	}
}

func TestAPreviewIsReadOnceAtATimeTheWayItIsShown(t *testing.T) {
	web := windowed("$1", "web", "@1", "@2")
	web.ShortID = "s1"
	web.Windows[1].Panes = []api.Pane{{ID: "%2"}}
	claude := api.Agent{ID: "a2", Kind: "claude", Pane: "%2", State: api.AgentSettled}
	fake := &coretest.Fake{Screens: map[string]string{"s1": "web screen", "s1@1": "editor"}, Replies: map[string]string{"a2": "Done."}}
	c := fake.NewCore(api.SessionList{All: []api.Session{web}, Agents: []api.Agent{claude}})
	c.ToggleWindows(web)
	entries := c.Entries([]api.Session{web})

	load := c.LoadPreview(entries[0])
	if load == nil || c.LoadPreview(entries[0]) != nil {
		t.Fatal("a read in flight was started again")
	}
	if _, loaded := c.PreviewOf(entries[0]); loaded {
		t.Fatal("a preview before its read")
	}
	if !c.Apply(load()) {
		t.Fatal("the read was refused")
	}
	if preview, loaded := c.PreviewOf(entries[0]); !loaded || preview.Screen != "web screen" {
		t.Fatalf("preview=%+v loaded=%v", preview, loaded)
	}
	c.Apply(c.LoadPreview(entries[1])())
	if preview, _ := c.PreviewOf(entries[1]); preview.Screen != "editor" {
		t.Fatalf("window preview=%+v", preview)
	}

	c.TogglePreviewText()
	if _, loaded := c.PreviewOf(entries[0]); loaded {
		t.Fatal("the terminal's read stood in for the agent's reply")
	}
	// The session's row and its agent's window read the reply of the agent
	// a reply goes to; the editor's window, which runs none, its screen.
	for _, entry := range entries[:3:3] {
		c.Apply(c.LoadPreview(entry)())
	}
	for index, want := range []core.Preview{{Agent: "a2", Reply: "Done."}, {Screen: "editor"}, {Agent: "a2", Reply: "Done."}} {
		preview, _ := c.PreviewOf(entries[index])
		var none *core.NoTargetError
		if preview.Screen != want.Screen || preview.Agent != want.Agent || preview.Reply != want.Reply || errors.As(preview.NoAgent, &none) != (want.Screen != "") {
			t.Errorf("entry %d: preview=%+v want=%+v", index, preview, want)
		}
	}
	if want := []api.SessionPreviewParams{
		{Host: api.LocalHost, Session: "s1"}, {Host: api.LocalHost, Session: "s1", Window: "@1"}, {Host: api.LocalHost, Session: "s1", Window: "@1"},
	}; !slices.Equal(fake.Previews, want) {
		t.Fatalf("screens read=%+v", fake.Previews)
	}
	if want := []api.ReadParams{{Agent: "a2", LastReply: true}, {Agent: "a2", LastReply: true}}; !slices.Equal(fake.Reads, want) {
		t.Fatalf("replies read=%+v", fake.Reads)
	}
}

func TestALatePreviewDoesNotBelongToAReplacementWithTheSameMuxID(t *testing.T) {
	old := local("$1", "old")
	old.ShortID = "s1"
	replacement := local("$1", "replacement")
	replacement.ShortID = "s2"
	fake := &coretest.Fake{Screens: map[string]string{"s1": "old screen", "s2": "new screen"}}
	c := open(fake, old)
	late := c.LoadPreview(core.Entry{Session: old})()
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{replacement}}})
	entry := core.Entry{Session: replacement}
	c.Apply(late)
	if got, loaded := c.PreviewOf(entry); loaded {
		t.Fatalf("replacement inherited a retired session's preview: %+v", got)
	}
	c.Apply(c.LoadPreview(entry)())
	if got, ok := c.PreviewOf(entry); !ok || got.Screen != "new screen" {
		t.Fatalf("replacement preview: %+v", got)
	}
}

func TestAFailedReadIsShownAndTriedAgain(t *testing.T) {
	fake := &coretest.Fake{PreviewErr: errors.New("host down")}
	c := open(fake, local("$1", "web"))
	entry := core.Entry{Session: local("$1", "web")}
	c.Apply(c.LoadPreview(entry)())
	if preview, _ := c.PreviewOf(entry); preview.Err == nil {
		t.Fatalf("preview=%+v", preview)
	}
	if c.LoadPreview(entry) == nil {
		t.Fatal("a failed read was not tried again")
	}
	if fake.Previews[0].Session != "$1" {
		t.Fatalf("a session without a short id was read as %q", fake.Previews[0].Session)
	}
}

func TestThePreviewSettingsAreRemembered(t *testing.T) {
	fake := &coretest.Fake{}
	c := open(fake, local("$1", "web"))
	if !c.PreviewShown() || c.PreviewReply() {
		t.Fatalf("defaults: shown=%v reply=%v", c.PreviewShown(), c.PreviewReply())
	}
	c.TogglePreview()()
	c.TogglePreviewText()()
	if c.PreviewShown() || !c.PreviewReply() || c.LoadPreview(core.Entry{Session: local("$1", "web")}) != nil {
		t.Fatalf("toggled: shown=%v reply=%v", c.PreviewShown(), c.PreviewReply())
	}
	if !slices.Equal(fake.Writes(core.SettingPreview), []string{"off"}) || !slices.Equal(fake.Writes(core.SettingPreviewText), []string{"agent"}) {
		t.Fatalf("writes preview=%v text=%v", fake.Writes(core.SettingPreview), fake.Writes(core.SettingPreviewText))
	}
	reopened := (&coretest.Fake{Remembered: map[string]string{core.SettingPreview: "off", core.SettingPreviewText: "agent"}}).NewCore(api.SessionList{})
	if reopened.PreviewShown() || !reopened.PreviewReply() {
		t.Fatalf("reopened: shown=%v reply=%v", reopened.PreviewShown(), reopened.PreviewReply())
	}
}
