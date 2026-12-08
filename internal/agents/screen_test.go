package agents

import (
	"regexp"
	"testing"

	"github.com/napisani/muxsy/internal/mux"
)

func view(screen string, x, y int) mux.View { return mux.ParseView(screen, x, y) }

func TestADraftOfSeveralLinesHolds(t *testing.T) {
	if got := PromptComposer(view("────\n❯ first line\n  second\n────\n", 8, 2), "❯", nil); !got.Draft {
		t.Errorf("prompted: %+v", got)
	}
	// The cursor on the first row, the second still holds text.
	if got := PromptComposer(view("────\n❯ \n  second\n────\n", 2, 1), "❯", nil); !got.Draft {
		t.Errorf("text below the cursor: %+v", got)
	}
	if got := RuledComposer(view("────\nfirst line\nsec\n──── INSERT\n", 3, 2), nil); !got.Draft {
		t.Errorf("ruled: %+v", got)
	}
}

func TestAFaintPlaceholderIsNoDraft(t *testing.T) {
	if got := PromptComposer(view("────\n❯ \x1b[2mTry \"fix lint\"\x1b[0m\n────\n", 2, 1), "❯", nil); got != (Composer{Found: true}) {
		t.Errorf("%+v", got)
	}
}

func TestAScreenWithNoComposerIsNotDeliverable(t *testing.T) {
	if got := PromptComposer(view("no composer here\n", 0, 0), "❯", nil); got.Found || got.Deliverable() {
		t.Errorf("prompted: %+v", got)
	}
	// A rule below the cursor does not open a composer.
	if got := RuledComposer(view("text\n────\n", 0, 0), nil); got.Found {
		t.Errorf("ruled: %+v", got)
	}
}

func TestADialogHoldsDeliveryOnlyAtTheLeftEdge(t *testing.T) {
	dialog := regexp.MustCompile(`(?m)^ ?Enter to confirm`)
	if got := PromptComposer(view(" Enter to confirm\n❯ \n", 2, 1), "❯", dialog); got.Deliverable() || !got.Dialog {
		t.Errorf("dialog: %+v", got)
	}
	if got := PromptComposer(view("⏺ It said:\n    Enter to confirm\n❯ \n", 2, 2), "❯", dialog); !got.Deliverable() {
		t.Errorf("quoted dialog: %+v", got)
	}
}
