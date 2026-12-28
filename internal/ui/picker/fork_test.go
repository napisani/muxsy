package picker

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

func TestFOpensTheForkFormOnTheRowsAgentAndEscClosesIt(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	agent.Kind = "claude"
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{})
	model.width, model.height = 100, 20
	model, _ = keys(t, model, key("F"))
	if model.core.Mode() != core.ModeForkForm {
		t.Fatalf("mode=%s footer=%q", model.core.Mode(), model.footer)
	}
	content := plain(model.View().Content)
	for _, want := range []string{"Fork a%1 (claude) in web", "▌empty: named after its session", "new worktree", "to a new claude in a new worktree, branched from its line"} {
		if !strings.Contains(content, want) {
			t.Fatalf("the form misses %q:\n%s", want, content)
		}
	}
	model, _ = keys(t, model, special(tea.KeyEscape))
	if model.core.Mode() == core.ModeForkForm {
		t.Fatal("esc left the fork form open")
	}
}

func TestResumeFieldsKeepPastedModelAndHonorCancel(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, &fakeActions{})
	model.recovery = &recoveryMenu{choices: []recoveryOption{{resume: "g1"}}}
	model, _ = keys(t, model, special(tea.KeyTab))
	updated, _ := model.Update(tea.PasteMsg{Content: "provider/model@v1"})
	model, _ = keys(t, asModel(t, updated), special(tea.KeyTab), key("h"))
	if got := model.recovery.tuning; got.Model != "provider/model@v1" || got.Effort != "h" {
		t.Fatalf("tuning=%+v", got)
	}
	model, _ = keys(t, model, ctrl('c'))
	if model.recovery != nil {
		t.Fatal("cancel left the resume editor open")
	}
}

func TestFOnARowWithNoAgentSaysSo(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "web"}}, &fakeActions{})
	model, _ = keys(t, model, key("F"))
	if model.core.Mode() == core.ModeForkForm || !strings.HasPrefix(model.footer, "Cannot fork: no agent runs in web") {
		t.Fatalf("mode=%s footer=%q", model.core.Mode(), model.footer)
	}
}

func TestAFailedForkSaysSoAndKeepsThePickerOpen(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "web"}, "%1", api.AgentSettled, api.OutcomeOK)
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{CreateErr: errors.New("the line exists")})
	model, quit := press(t, model, key("F"), special(tea.KeyEnter))
	if quit || model.footer != "Could not fork the agent: the line exists" || model.footerTone != footerError {
		t.Fatalf("footer=%q quit=%v", model.footer, quit)
	}
}
