package mux_test

import (
	"testing"

	"github.com/napisani/muxsy/internal/mux"
)

func TestParseViewBlanksFaintTextInTyped(t *testing.T) {
	// As Codex draws its idle composer, then a hyperlink and a colour reset
	// that leaves the faint text faint.
	styled := "\x1b[1m›\x1b[0m \x1b[2mAsk Codex\x1b[0m\n\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\ \x1b[2;38;5;90mdim\x1b[39m still\x1b[22m typed\n\x1b[90mgrey\x1b[0m \x1b[38;2;90;2;2mred\x1b[m"
	got := mux.ParseView(styled, 2, 0)
	want := mux.View{
		Screen: "› Ask Codex\nlink dim still typed\ngrey red",
		Styled: styled,
		Typed:  "›          \nlink           typed\n     red",
		X:      2,
	}
	if got != want {
		t.Fatalf("view=%+v, want %+v", got, want)
	}
}

// A screen's hash follows its text and cursor, so a caller can tell the
// pane moved on; a color alone changing is not the program moving on.
func TestAViewsHashFollowsItsTextAndCursorNotItsColors(t *testing.T) {
	plain := mux.ParseView("1. Yes\n2. No", 0, 0)
	if mux.ParseView("\x1b[1m1. Yes\x1b[0m\n2. No", 0, 0).Hash() != plain.Hash() {
		t.Error("a color changed the hash")
	}
	for _, other := range []mux.View{mux.ParseView("1. Yes\n2. No", 0, 1), mux.ParseView("1. Yes\n2. Never", 0, 0)} {
		if other.Hash() == plain.Hash() {
			t.Errorf("%+v hashes as %+v does", other, plain)
		}
	}
}
