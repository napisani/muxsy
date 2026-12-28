package opencode_test

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/opencode"
	"github.com/napisani/muxsy/internal/mux"
)

func TestComposerKeepsDraftAboveABlankLine(t *testing.T) {
	t.Parallel()
	view := mux.ParseView(strings.Join([]string{
		"  ┃", "  ┃  first line", "  ┃", "  ┃", "  ┃", "  ┃  Build · Test Model Test",
		"  ╹▀▀▀▀▀", "  muxsy:ses_test  /tmp/example     ctrl+p commands",
	}, "\n"), 5, 3)
	if got := (opencode.Program{}).Composer(view); got != (agents.Composer{Found: true, Draft: true, Scoped: true, Session: "ses_test"}) {
		t.Fatalf("composer with draft above cursor: %+v", got)
	}
}

func TestComposerHoldsUntilAModelIsReady(t *testing.T) {
	t.Parallel()
	for _, example := range []struct{ name, status string }{
		{name: "loading", status: "┃"},
		{name: "no model", status: "┃  Build · No provider selected"},
		{name: "unavailable model", status: "┃  Build · Test Model (unavailable)"},
		{name: "shell mode", status: "┃  Shell"},
	} {
		t.Run(example.name, func(t *testing.T) {
			view := mux.ParseView("  ┃\n  ┃\n  ┃\n  "+example.status+"\n  ╹▀▀▀▀▀\n  muxsy:new  /tmp/example     ctrl+p commands", 5, 1)
			if got := (opencode.Program{}).Composer(view); got.Deliverable() {
				t.Fatalf("unsafe delivery to %+v", got)
			}
		})
	}
}

func TestComposerDoesNotMistakeTheConversationForAnEditor(t *testing.T) {
	t.Parallel()
	view := mux.ParseView(strings.Join([]string{
		"  ┃", "  ┃  conversation history", "  ┃", "", "  ┃", "  ┃", "  ┃", "  ┃  Build · Test Model Test",
		"  ╹▀▀▀▀▀", "  muxsy:ses_test  /tmp/example     ctrl+p commands",
	}, "\n"), 5, 1)
	if got := (opencode.Program{}).Composer(view); got.Found {
		t.Fatalf("cursor outside editor: %+v", got)
	}
}
