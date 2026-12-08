package core_test

import (
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

func TestAPromptTakesTypingAndPastesAlike(t *testing.T) {
	prompt := core.Prompt{}.Type("fix ").Type("the\r\ncache\rkey\tnow\x1b[31m\x00")
	if got := prompt.Text(); got != "fix the\ncache\nkey now[31m" {
		t.Fatalf("text=%q", got)
	}
	prompt = prompt.Newline().Type("é").Backspace().Backspace()
	if got := prompt.Text(); got != "fix the\ncache\nkey now[31m" {
		t.Fatalf("after a newline and two backspaces: %q", got)
	}
	if !(core.Prompt{}).Backspace().Empty() {
		t.Fatal("backspace on nothing wrote something")
	}
}

func TestTheFormsPromptKeepsThePastedLinesAndOtherTextFieldsTakeThemAsSpaces(t *testing.T) {
	form := typed(loaded(api.LocalHost, ""), "") // the prompt has the focus
	form = form.Paste("first line\nsecond line\n").Newline().Type("third")
	if got := form.Text(core.FieldPrompt); got != "first line\nsecond line\n\nthird" {
		t.Fatalf("prompt=%q", got)
	}
	form = focused(t, form, core.FieldName).Paste("my\nsession ").Newline()
	if got := form.Text(core.FieldName); got != "my session" {
		t.Fatalf("name=%q", got)
	}
	form = focused(t, form, core.FieldHost).Paste("supermicro")
	if host := form.Host().Host; host != api.LocalHost {
		t.Fatalf("a paste picked the host %q", host)
	}
}
