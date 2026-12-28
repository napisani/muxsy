package relay

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
)

// What a peer says about its windows and agents reaches this host's
// terminal, so it arrives without control characters.
func TestAPeersWindowsAndAgentsLoseTheirControlCharacters(t *testing.T) {
	l := &link{config: host.Config{Name: "box"}}
	session := l.local(api.Session{Name: "web", Windows: []api.Window{{Name: "logs\x1b]8;;https://x\x07"}}})
	agent := l.agent(api.Agent{ID: "a1\x1b[2J", Kind: "claude\x1b]0;title\x07", State: "work\x1bing", Model: "test\x1b", Effort: "high\x07"})
	for _, text := range []string{session.Windows[0].Name, agent.ID, agent.Kind, string(agent.State), agent.Model, agent.Effort} {
		if strings.ContainsRune(text, '\x1b') || strings.ContainsRune(text, '\x07') {
			t.Errorf("%q kept a control character", text)
		}
	}
	if agent.Host != "box" {
		t.Errorf("host=%q", agent.Host)
	}
}

func TestAPeersPaneDirectoriesAndProgramsLoseTheirControlCharacters(t *testing.T) {
	l := &link{config: host.Config{Name: "box"}}
	original := api.Session{Name: "web", Windows: []api.Window{{Panes: []api.Pane{{ID: "%1", Dir: "/src\x1b[2J", Program: "vi\x07m"}}}}}
	pane := l.local(original).Windows[0].Panes[0]
	if pane.Dir != "/src[2J" || pane.Program != "vim" {
		t.Fatalf("pane=%+v", pane)
	}
	if original.Windows[0].Panes[0].Dir != "/src\x1b[2J" {
		t.Fatal("the peer's own row was changed in place")
	}
}

func TestAPeersLayoutLosesItsControlCharactersAndItsExcessDepth(t *testing.T) {
	l := &link{config: host.Config{Name: "box"}}
	layout := &api.Layout{Horizontal: true, Percent: 50, First: &api.Layout{Pane: "%1\x1b[2J"}, Second: &api.Layout{Pane: "%2"}}
	cleaned := l.local(api.Session{Windows: []api.Window{{Layout: layout}}}).Windows[0].Layout
	if cleaned.First.Pane != "%1[2J" || cleaned.Second.Pane != "%2" || cleaned.Percent != 50 {
		t.Fatalf("layout=%+v first=%+v", cleaned, cleaned.First)
	}
	if layout.First.Pane != "%1\x1b[2J" {
		t.Fatal("the peer's own row was changed in place")
	}
	deep := &api.Layout{Pane: "%1"}
	for range maxLayoutDepth + 10 {
		deep = &api.Layout{First: deep, Second: &api.Layout{Pane: "%2"}}
	}
	if l.local(api.Session{Windows: []api.Window{{Layout: deep}}}).Windows[0].Layout == nil {
		t.Fatal("the top of a deep layout was dropped with its bottom")
	}
}
