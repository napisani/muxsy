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

func TestParseViewBlanksNeutralGreyTextInTyped(t *testing.T) {
	// As Devin draws its idle composer with and without true colour; red and
	// white stay typed.
	styled := "\x1b[39m❭ \x1b[38;2;128;128;128mAsk Devin\x1b[39m\n❭ \x1b[38;5;244mAsk Devin\x1b[39m \x1b[38;5;160mred\x1b[38;2;255;255;255m white"
	got := mux.ParseView(styled, 2, 0)
	if want := "❭          \n❭           red white"; got.Typed != want {
		t.Fatalf("typed=%q, want %q", got.Typed, want)
	}
}

// A colour cut short, as a capture can end mid-sequence, is no grey and
// does not stop the parse.
func TestParseViewReadsAnExtendedColourCutShort(t *testing.T) {
	for _, styled := range []string{"\x1b[38;5mtyped", "\x1b[38;2;128mtyped", "\x1b[38mtyped"} {
		if got := mux.ParseView(styled, 0, 0); got.Typed != "typed" {
			t.Errorf("%q: typed=%q", styled, got.Typed)
		}
	}
}

// A charset designation, which WezTerm writes before each run of styles, is
// no text.
func TestParseViewDropsCharsetDesignations(t *testing.T) {
	got := mux.ParseView("› \x1b(B\x1b[0;2mAsk Codex\x1b(B\x1b[0m\n\x1b)0x", 2, 0)
	if got.Screen != "› Ask Codex\nx" || got.Typed != "›          \nx" {
		t.Fatalf("screen=%q typed=%q", got.Screen, got.Typed)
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
