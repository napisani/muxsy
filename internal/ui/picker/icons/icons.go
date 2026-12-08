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

// Pull request glyphs are Nerd Font octicons.
const (
	// PullRequestOpen is nf-oct-git_pull_request.
	PullRequestOpen = "\uf407"
	// PullRequestDraft is nf-oct-git_pull_request_draft.
	PullRequestDraft = "\uf4dd"
	// PullRequestMerged is nf-oct-git_merge.
	PullRequestMerged = "\uf419"
	// PullRequestClosed is nf-oct-git_pull_request_closed.
	PullRequestClosed = "\uf4dc"
	// Stack is nf-oct-stack, shown when a stack has no shape of its own.
	Stack = "\uf51e"
)

var stackShapes = [...]string{"●", "■", "▲", "◆", "⬢"}

// StackShapes marks stack families and returns a copy, so callers cannot
// change the set. Each shape must be one cell wide, like Stack, because the
// pull request column is sized on that assumption.
func StackShapes() [len(stackShapes)]string { return stackShapes }
