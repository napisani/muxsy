package core

import (
	"slices"

	"github.com/napisani/muxsy/api"
)

// Screen is the list the picker shows.
type Screen uint8

const (
	ScreenSessions Screen = iota
	ScreenInbox
	ScreenAutomations
)

// PendingRemoval is a removal waiting to be confirmed: a Session's, or an
// automation's.
type PendingRemoval struct {
	Session    *api.Session
	Automation *api.Automation
}

// CategoryChoice is the open category chooser: the Session it moves, and the
// index in Categories of the Category chosen.
type CategoryChoice struct {
	Session api.Session
	Index   int
}

// screens is where the picker is: the list shown, whether keys over it are
// commands or filter text, and the dialog open over it.
type screens struct {
	shown Screen
	// Only the Sessions list opens in insert mode.
	commands       bool
	filtering      bool
	filteringInbox bool
	help           bool
	pending        *PendingRemoval
	choice         *CategoryChoice
	// facetMenu is open over the list, and labelling is the Session whose
	// labels are being edited.
	facetMenu bool
	labelling *api.Session
	// gone is a pending Session removal dropped because the Session went,
	// until taken.
	gone *api.Session
}

// Mode is the context keys are read in: the form or dialog open over the
// list, else the list's own. When several are open, the first listed here
// takes the keys.
func (c *Core) Mode() Mode {
	_, answering := c.Answer()
	switch {
	case c.creating.form != nil:
		return ModeCreateForm
	case c.forking != nil:
		return ModeForkForm
	case c.at.help:
		return ModeHelp
	case c.at.pending != nil:
		return ModeConfirm
	case c.at.choice != nil:
		return ModeCategoryChooser
	case c.at.labelling != nil:
		return ModeLabel
	case c.at.facetMenu:
		return ModeFacets
	case answering:
		return ModeAnswer
	case c.replyingTo != "":
		return ModeReply
	}
	switch c.at.shown {
	case ScreenInbox:
		if c.at.filteringInbox {
			return ModeInboxFilter
		}
		return ModeInbox
	case ScreenAutomations:
		if c.at.filtering {
			return ModeAutomationFilter
		}
		return ModeAutomations
	}
	if c.at.commands {
		return ModeNormal
	}
	return ModeInsert
}

// Listing reports whether keys go to the list itself, with no dialog over it.
func (m Mode) Listing() bool { return m == ModeInsert || m == ModeNormal }

// Screen is the list shown.
func (c *Core) Screen() Screen { return c.at.shown }

// ShowScreen shows screen, or the sessions when screen is already shown.
// Each screen keeps its own mode across the switch.
func (c *Core) ShowScreen(screen Screen) {
	if c.at.shown == screen {
		screen = ScreenSessions
	}
	c.at.shown = screen
}

// TypeFilter sends the keys over the shown list into its filter, or with
// false takes them as commands, keeping the filter.
func (c *Core) TypeFilter(typing bool) {
	switch c.at.shown {
	case ScreenSessions:
		c.at.commands = !typing
	case ScreenAutomations:
		c.at.filtering = typing
	case ScreenInbox:
		c.at.filteringInbox = typing
	}
}

// TypingFilter reports whether keys over the shown list type into its filter.
func (c *Core) TypingFilter() bool {
	switch c.at.shown {
	case ScreenSessions:
		return !c.at.commands
	case ScreenAutomations:
		return c.at.filtering
	case ScreenInbox:
		return c.at.filteringInbox
	}
	return false
}

// OpenFacetMenu opens the filter menu over the shown list, and CloseFacetMenu
// returns to the list.
func (c *Core) OpenFacetMenu()  { c.at.facetMenu = true }
func (c *Core) CloseFacetMenu() { c.at.facetMenu = false }

// EditLabels opens the label prompt on session, and CloseLabels closes it.
func (c *Core) EditLabels(session api.Session) { c.at.labelling = &session }
func (c *Core) CloseLabels()                   { c.at.labelling = nil }

// Labelling is the Session whose labels are being edited.
func (c *Core) Labelling() (api.Session, bool) {
	if c.at.labelling == nil {
		return api.Session{}, false
	}
	return *c.at.labelling, true
}

// OpenHelp opens the help view over whatever is open; CloseHelp returns to it.
func (c *Core) OpenHelp()  { c.at.help = true }
func (c *Core) CloseHelp() { c.at.help = false }

// AskRemoveSession and AskRemoveAutomation hold a removal until it is
// confirmed or kept.
func (c *Core) AskRemoveSession(session api.Session) {
	c.at.pending = &PendingRemoval{Session: &session}
}

func (c *Core) AskRemoveAutomation(automation api.Automation) {
	c.at.pending = &PendingRemoval{Automation: &automation}
}

// Pending is the removal waiting to be confirmed; false when none is.
func (c *Core) Pending() (PendingRemoval, bool) {
	if c.at.pending == nil {
		return PendingRemoval{}, false
	}
	return *c.at.pending, true
}

// KeepPending drops the removal waiting to be confirmed.
func (c *Core) KeepPending() { c.at.pending = nil }

// ConfirmPending starts the removal waiting to be confirmed; nil when none
// waits, or its Session's removal is already running.
func (c *Core) ConfirmPending() Task {
	pending := c.at.pending
	c.at.pending = nil
	switch {
	case pending == nil:
		return nil
	case pending.Automation != nil:
		return c.RemoveAutomation(*pending.Automation)
	}
	return c.Remove(*pending.Session)
}

// TakeGone is a pending Session removal dropped because the Session went,
// once.
func (c *Core) TakeGone() (api.Session, bool) {
	gone := c.at.gone
	c.at.gone = nil
	if gone == nil {
		return api.Session{}, false
	}
	return *gone, true
}

// dropGone drops a pending Session removal whose Session is no longer listed.
func (c *Core) dropGone() {
	pending := c.at.pending
	if pending == nil || pending.Session == nil {
		return
	}
	ref := pending.Session.Ref()
	for _, row := range c.rows {
		if row.Ref() == ref {
			return
		}
	}
	c.at.pending, c.at.gone = nil, pending.Session
}

// ChooseCategory opens the category chooser on session, at its Category.
func (c *Core) ChooseCategory(session api.Session) {
	index := max(slices.Index(c.tabs.names, c.categoryOf(session)), 0)
	c.at.choice = &CategoryChoice{Session: session, Index: index}
}

// Choice is the open category chooser; false when it is closed.
func (c *Core) Choice() (CategoryChoice, bool) {
	if c.at.choice == nil {
		return CategoryChoice{}, false
	}
	return *c.at.choice, true
}

// MoveChoice chooses the Category delta places on, wrapping around.
func (c *Core) MoveChoice(delta int) {
	count := len(c.Categories())
	if c.at.choice == nil || count == 0 {
		return
	}
	c.at.choice.Index = ((c.at.choice.Index+delta)%count + count) % count
}

// CancelChoice closes the category chooser.
func (c *Core) CancelChoice() { c.at.choice = nil }

// AssignChoice closes the chooser and moves its Session to the Category
// chosen; nil when it is closed.
func (c *Core) AssignChoice() Task {
	choice := c.at.choice
	c.at.choice = nil
	categories := c.Categories()
	if choice == nil || choice.Index >= len(categories) {
		return nil
	}
	return c.MoveSession(choice.Session, categories[choice.Index])
}

// FollowUp is the Task an Event Apply accepted leads to; nil when none does.
func (c *Core) FollowUp(event Event) Task {
	switch ev := event.(type) {
	case ChoicesLoaded:
		// The host's agents arriving can show the model field.
		return c.creating.models()
	case AnswerRead, AnswerSent:
		return c.NextAnswer()
	case AutomationsChanged:
		if c.at.shown == ScreenAutomations {
			return c.LoadAutomations()
		}
	case AutomationsLoaded:
		if c.ListAgain() {
			return c.LoadAutomations()
		}
	case AutomationActed:
		// A pause the daemon refused is shown undone by listing again.
		if ev.Err != nil && ev.Action == AutomationPause {
			return c.LoadAutomations()
		}
	}
	return nil
}
