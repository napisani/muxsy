// Package icons declares every glyph the picker draws, as constants in one
// place.
//
// Nerd Font glyphs are escapes because many fonts render them as nothing.
package icons

const (
	// Removing marks a Session whose removal is in flight.
	Removing = "🗑️"
	// Alert marks a Session with an alert.
	Alert = "🔔"
	// Pinned marks an agent pinned in the inbox.
	Pinned = "📌"
)

const (
	ChecksPassing = "C✓"
	ChecksFailing = "C✗"
	ChecksPending = "C…"

	ReviewApproved         = "R✓"
	ReviewChangesRequested = "R!"
	ReviewRequired         = "R?"
)

// The glyphs of a review's state are Nerd Font octicons.
const (
	// ReviewOpen is nf-oct-git_pull_request.
	ReviewOpen = "\uf407"
	// ReviewDraft is nf-oct-git_pull_request_draft.
	ReviewDraft = "\uf4dd"
	// ReviewMerged is nf-oct-git_merge.
	ReviewMerged = "\uf419"
	// ReviewClosed is nf-oct-git_pull_request_closed.
	ReviewClosed = "\uf4dc"
	// Stack is nf-oct-stack, shown when a stack has no shape of its own.
	Stack = "\uf51e"
)

var stackShapes = [...]string{"●", "■", "▲", "◆", "⬢"}

// StackShapes marks stack families and returns a copy, so callers cannot
// change the set. Each shape must be one cell wide, like Stack, because the
// review column is sized on that assumption.
func StackShapes() [len(stackShapes)]string { return stackShapes }
