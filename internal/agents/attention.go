package agents

import (
	"errors"
	"fmt"
	"time"
)

// Status is what an agent needs from a person, derived from its record: see
// Agent.Attention.
type Status string

const (
	// StatusNeedsYou is an agent that asks, or whose last turn failed and has
	// not been seen.
	StatusNeedsYou Status = "needs_you"
	// StatusUnread is an agent that came to rest after a turn that ended well,
	// or exited, since it was seen.
	StatusUnread  Status = "unread"
	StatusWorking Status = "working"
	// StatusIdle is an agent with nothing to look at.
	StatusIdle Status = "idle"
	// StatusSnoozed and StatusSettled are agents a person hid.
	StatusSnoozed Status = "snoozed"
	StatusSettled Status = "settled"
)

// Reason says why an agent is needs_you or unread.
type Reason string

const (
	ReasonAsking   Reason = "asking"
	ReasonFailed   Reason = "failed"
	ReasonFinished Reason = "finished"
	ReasonExited   Reason = "exited"
)

// Marks are what a person sets on an agent, and live as long as its record.
// A mark is a time compared with Agent.Since, so marking edits no state.
type Marks struct {
	SeenAt    time.Time `json:"seen_at,omitzero"`
	SettledAt time.Time `json:"settled_at,omitzero"`
	// SnoozedAt is when the snooze was set: an agent that asks after it
	// comes back before SnoozedUntil.
	SnoozedAt    time.Time `json:"snoozed_at,omitzero"`
	SnoozedUntil time.Time `json:"snoozed_until,omitzero"`
	Pinned       bool      `json:"pinned,omitempty"`
}

// Attention is an agent's status and the marks behind it.
type Attention struct {
	Status Status
	Reason Reason
	// ReturnedAt is when the agent last changed state: came back to the
	// person, or went to work.
	ReturnedAt time.Time
	Marks
}

// Attention derives what the agent needs from a person at now. It stores
// nothing: a snooze ending is a different answer to the same record.
func (a Agent) Attention(now time.Time) Attention {
	status, reason := a.base()
	snoozed := now.Before(a.SnoozedUntil) &&
		!(status == StatusNeedsYou && a.Since.After(a.SnoozedAt))
	// A person settles what they are done with, not what still waits on them.
	settled := !a.SettledAt.IsZero() && !a.Since.After(a.SettledAt) && reason != ReasonAsking
	switch {
	case settled:
		status = StatusSettled
	case snoozed:
		status = StatusSnoozed
	}
	return Attention{Status: status, Reason: reason, ReturnedAt: a.Since, Marks: a.Marks}
}

// base is the status before a person's hiding. A turn the person aborted is
// not unread: they were looking.
func (a Agent) base() (Status, Reason) {
	unseen := a.Since.After(a.SeenAt)
	switch {
	case a.State.Asking():
		return StatusNeedsYou, ReasonAsking
	case a.State == Settled && a.Outcome == Errored && unseen:
		return StatusNeedsYou, ReasonFailed
	case a.State == Settled && a.Outcome == OK && unseen:
		return StatusUnread, ReasonFinished
	case a.State == Exited && unseen:
		return StatusUnread, ReasonExited
	case a.State == Working, a.State == Unknown && a.Source == Started:
		return StatusWorking, ""
	}
	return StatusIdle, ""
}

// MarkAction is one thing a person does to an agent's marks.
type MarkAction string

const (
	MarkSeen     MarkAction = "seen"
	MarkSnooze   MarkAction = "snooze"
	MarkUnsnooze MarkAction = "unsnooze"
	MarkSettle   MarkAction = "settle"
	MarkUnsettle MarkAction = "unsettle"
	MarkPin      MarkAction = "pin"
	MarkUnpin    MarkAction = "unpin"
)

// MaxSnooze bounds a snooze, so a typed year does not hide an agent for good.
const MaxSnooze = 30 * 24 * time.Hour

// ErrBadMark is a mark the agent does not take: an action muxsy does not
// know, or a snooze that does not end in the next MaxSnooze.
var ErrBadMark = errors.New("not a mark the agent takes")

// Mark applies action at now. until ends a snooze. A nonzero through bounds
// seen to the result shown and requires that same result for settle.
func (a *Agent) Mark(action MarkAction, now, until, through time.Time) error {
	switch action {
	case MarkSeen:
		if through.IsZero() || through.After(now) {
			through = now
		}
		a.SeenAt = later(a.SeenAt, through)
	case MarkSnooze:
		if !until.After(now) || until.After(now.Add(MaxSnooze)) {
			return fmt.Errorf("%w: a snooze ends after now and within %s", ErrBadMark, MaxSnooze)
		}
		a.SnoozedAt, a.SnoozedUntil = now, until
	case MarkUnsnooze:
		a.SnoozedAt, a.SnoozedUntil = time.Time{}, time.Time{}
	case MarkSettle:
		// A bulk settle must not hide a new turn that arrived after the list was shown.
		if !through.IsZero() && !through.Equal(a.Since) {
			return fmt.Errorf("%w: the agent changed since it was shown", ErrBadMark)
		}
		// Handling an item is seeing it.
		a.SettledAt, a.SeenAt = now, later(a.SeenAt, now)
	case MarkUnsettle:
		a.SettledAt = time.Time{}
	case MarkPin:
		a.Pinned = true
	case MarkUnpin:
		a.Pinned = false
	default:
		return fmt.Errorf("%w: %q", ErrBadMark, action)
	}
	return nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
