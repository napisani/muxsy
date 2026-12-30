package core

import (
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
)

// Event reports the outcome of a finished Task. Every Event is a value of one
// of the types below; a view switches on its type.
type Event interface{ event() }

// Task is the work of one started operation, to run off the view's goroutine.
type Task func() Event

// SwitchFinished reports session.switch.
type SwitchFinished struct {
	Ref api.SessionRef
	Err error
	// Warning is what went wrong after a switch that happened, which the
	// view shows instead of closing.
	Warning string
}

// CreateFinished reports creation and the switch, unless a source warning
// must be acknowledged before switching to Session.
type CreateFinished struct {
	Err      error
	Session  api.Session
	Warnings []string
}

// ForkFinished reports agent.fork, which includes the switch to the new
// Session.
type ForkFinished struct{ Err error }

// ChoicesLoaded reports what one host offers the new-session form.
type ChoicesLoaded struct {
	Choices HostChoices
	// load is the form opening it answers.
	load int
}

// ModelsLoaded reports the models an agent kind lists on a host, for the
// form opening load.
type ModelsLoaded struct {
	For     ModelsFor
	Choices ModelChoices
	load    int
}

// RemovalFinished reports session.remove.
type RemovalFinished struct{ Outcome Outcome }

// CategoryMoved reports session.reassign_category. Refreshed is true when
// Current holds the rows reloaded after the move; it is false on failure and
// when a newer scan of the Host will deliver them.
type CategoryMoved struct {
	Ref       api.SessionRef
	Category  string
	Current   api.SessionList
	Refreshed bool
	Err       error
}

// ActiveCategorySaved reports that the shown Category was remembered for the
// next launch.
type ActiveCategorySaved struct {
	Category string
	Err      error
}

// SortSaved reports that the Sort Order was remembered for the next launch.
type SortSaved struct {
	Order sortorder.Order
	Err   error
}

// TagsSaved reports that the quick-jump tags were remembered for the next
// launch.
type TagsSaved struct{ Err error }

// PreviewLoaded reports one read of what an Entry's pane shows.
type PreviewLoaded struct {
	Preview Preview
	key     previewKey
}

// PreviewSaved reports that a preview setting was remembered for the next
// launch.
type PreviewSaved struct{ Err error }

// ReplySent reports agent.reply: the send as far as it got while followed,
// to the agent of Kind in Session. Err is a send that failed, Following a
// send whose delivery could not be followed.
type ReplySent struct {
	Kind      string
	Session   string
	Text      string
	Send      api.Send
	Err       error
	Following error
	recipient string
}

// ReplyRead is the last reply agent.copy_reply asked for, empty before the
// agent has one.
type ReplyRead struct {
	Reply string
	Err   error
}

// ReviewOpened reports review.open.
type ReviewOpened struct{ Err error }

// SnapshotChanged reports that the Sessions changed outside the picker, as
// the daemon saw them. Problem, when set, is why changes may stop arriving.
type SnapshotChanged struct {
	Current api.SessionList
	Problem string
	// Preferences is set on reconnect, not for ordinary list updates.
	Preferences map[string]string
}

func (SwitchFinished) event()      {}
func (CreateFinished) event()      {}
func (ForkFinished) event()        {}
func (ChoicesLoaded) event()       {}
func (ModelsLoaded) event()        {}
func (RemovalFinished) event()     {}
func (CategoryMoved) event()       {}
func (ActiveCategorySaved) event() {}
func (SortSaved) event()           {}
func (TagsSaved) event()           {}
func (ReviewOpened) event()        {}
func (ReplyRead) event()           {}
func (PreviewLoaded) event()       {}
func (PreviewSaved) event()        {}
func (ReplySent) event()           {}
func (SnapshotChanged) event()     {}
