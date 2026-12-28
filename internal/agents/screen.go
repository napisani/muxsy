package agents

import (
	"regexp"
	"strings"

	"github.com/napisani/muxsy/internal/mux"
)

// Composer is what an agent's screen says about typing into it now.
type Composer struct {
	// Found is false when no composer can be read: a dialog may have
	// replaced it, or the agent draws one muxsy does not know. Between
	// turns, Dialog, or no composer once the agent has reported, blocks it
	// (Agent.Look).
	Found bool
	// Draft is text someone has typed and not sent.
	Draft bool
	// Dialog is a question or approval the agent is waiting on.
	Dialog bool
	Busy   bool
	// Scoped composers identify the native conversation they can submit to.
	// An empty Session on a scoped composer is a new conversation.
	Scoped  bool
	Session string
}

// Deliverable reports whether a message may be pasted now without
// answering a dialog or joining someone's draft.
func (c Composer) Deliverable() bool { return c.Found && !c.Draft && !c.Dialog && !c.Busy }

// Targets reports whether the composer belongs to the intended conversation.
func (c Composer) Targets(session string) bool { return !c.Scoped || c.Session == session }

// composerReach is how many rows above the cursor a composer's first row
// may sit, for a draft of several lines.
const composerReach = 12

// PromptComposer reads a composer whose first row opens with prompt, as
// Claude's and Codex's do, from an agent's view. dialog, when not nil,
// matches a screen asking the user something, which text typed then would
// answer. Any text in the composer not drawn faint, on either side of the
// cursor, is a draft; a placeholder is drawn faint.
func PromptComposer(view mux.View, prompt string, dialog *regexp.Regexp) Composer {
	return readComposer(view, dialog, func(rows []string, top int) (int, int, bool) {
		if strings.HasPrefix(rows[top], prompt) {
			return top, len([]rune(prompt)), true
		}
		return 0, 0, false
	})
}

// RuledComposer reads a composer drawn as the rows between two rules, as
// Pi's editor is.
func RuledComposer(view mux.View, dialog *regexp.Regexp) Composer {
	return readComposer(view, dialog, func(rows []string, top int) (int, int, bool) {
		if top < view.Y && isRule(rows[top]) {
			return top + 1, 0, true
		}
		return 0, 0, false
	})
}

// readComposer walks up from the cursor to the row opens takes for the
// composer's start, which gives the row and column its text begins at; the
// composer runs from there down past the cursor to a blank row or a rule.
func readComposer(view mux.View, dialog *regexp.Regexp, opens func(rows []string, top int) (first, skip int, ok bool)) Composer {
	rows, typed := strings.Split(view.Screen, "\n"), strings.Split(view.Typed, "\n")
	composer := Composer{Dialog: dialog != nil && dialog.MatchString(view.Screen)}
	y := view.Y
	if y < 0 || y >= len(rows) || len(typed) != len(rows) {
		return composer
	}
	for top := y; top >= 0 && top >= y-composerReach; top-- {
		if first, skip, ok := opens(rows, top); ok {
			composer.Found = true
			composer.Draft = drafted(typed, first, skip, y)
			return composer
		}
	}
	return composer
}

// drafted reports text in the composer whose first row is first, from rune
// skip of it, through the cursor's row y and the rows below it up to a blank
// row or a rule.
func drafted(typed []string, first, skip, y int) bool {
	for index := first; index < len(typed); index++ {
		row := []rune(typed[index])
		if index > y && (strings.TrimSpace(string(row)) == "" || isRule(string(row))) {
			return false
		}
		if index == first {
			row = row[min(skip, len(row)):]
		}
		if strings.TrimSpace(string(row)) != "" {
			return true
		}
	}
	return false
}

// isRule is a row of box-drawing dashes, as Pi draws around its editor.
func isRule(row string) bool {
	trimmed := strings.TrimSpace(row)
	return strings.HasPrefix(trimmed, "────")
}
