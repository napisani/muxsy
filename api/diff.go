package api

import (
	"bytes"
	"encoding/json"
)

// Diff lists the events that turn previous into next: Sessions, known by host
// and short id since every host numbers its own, then the list's own fields.
func Diff(previous, next SessionList) []Event {
	before := make(map[string]Session, len(previous.All))
	for _, session := range previous.All {
		before[sessionKey(session)] = session
	}
	after := make(map[string]bool, len(next.All))
	for _, session := range next.All {
		after[sessionKey(session)] = true
	}
	var events []Event
	for _, session := range previous.All {
		if !after[sessionKey(session)] {
			events = append(events, Event{Type: EventSessionRemoved, Session: &Session{Host: session.Host, ShortID: session.ShortID}})
		}
	}
	for _, session := range next.All {
		old, existed := before[sessionKey(session)]
		switch {
		case !existed:
			events = append(events, Event{Type: EventSessionAdded, Session: &session})
		case !sameJSON(old, session):
			events = append(events, Event{Type: EventSessionChanged, Session: &session})
		}
	}
	if !sameJSON(listFields(previous), listFields(next)) {
		fields := listFields(next)
		events = append(events, Event{Type: EventListChanged, List: &fields})
	}
	return events
}

// listFields is list without its rows.
func listFields(list SessionList) SessionList {
	list.All = nil
	return list
}

func sessionKey(session Session) string {
	return session.Host + "/" + session.ShortID
}

// sameJSON reports whether a and b read the same to a client, which sees
// only their JSON. A value that cannot be encoded counts as changed.
func sameJSON[T any](a, b T) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}
