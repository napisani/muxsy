package core

import "github.com/napisani/muxsy/api"

// Entry is one row of the list: a Session, or one of its windows listed
// under it.
type Entry struct {
	Session api.Session
	// Window is the window the row is for; nil on the Session's own row.
	Window *api.Window
	// Last marks the Session's last window row.
	Last bool
	// Pane is the pane of the one agent the Entry stands for, as an inbox row
	// does: a reply, an answer and the preview go to that agent, not to
	// whichever agent shares its window.
	Pane string
	// Group is the facet value the row is listed under in a grouped list, and
	// GroupTitle how it reads.
	Group, GroupTitle string
}

// EntryKey names an Entry across refreshes; Window is empty on a Session's
// own row.
type EntryKey struct {
	Ref    api.SessionRef
	Window string
	Pane   string
}

func (e Entry) Key() EntryKey {
	key := EntryKey{Ref: e.Session.Ref(), Pane: e.Pane}
	if e.Window != nil {
		key.Window = e.Window.ID
	}
	return key
}

// Folds reports whether a Session's windows can be listed under it, which a
// Session of one window does not need.
func Folds(session api.Session) bool { return len(session.Windows) > 1 }

// Unfolded reports whether a Session's windows are listed under it.
func (c *Core) Unfolded(session api.Session) bool {
	return Folds(session) && c.unfolded[session.Ref()]
}

// Entries lists sessions in order, each followed by its windows when they
// are unfolded.
func (c *Core) Entries(sessions []api.Session) []Entry {
	entries := make([]Entry, 0, len(sessions))
	for _, session := range sessions {
		entries = append(entries, Entry{Session: session})
		if !c.Unfolded(session) {
			continue
		}
		for index := range session.Windows {
			entries = append(entries, Entry{Session: session, Window: &session.Windows[index], Last: index == len(session.Windows)-1})
		}
	}
	return entries
}

// ToggleWindows lists a Session's windows under it, or stops listing them.
func (c *Core) ToggleWindows(session api.Session) {
	if !Folds(session) {
		return
	}
	ref := session.Ref()
	if c.unfolded[ref] {
		delete(c.unfolded, ref)
	} else {
		c.unfolded[ref] = true
	}
}

// ToggleAllWindows lists the windows of every one of sessions that folds, or
// when all of them are listed already, folds them all.
func (c *Core) ToggleAllWindows(sessions []api.Session) {
	all := true
	for _, session := range sessions {
		all = all && (!Folds(session) || c.unfolded[session.Ref()])
	}
	for _, session := range sessions {
		switch {
		case all:
			delete(c.unfolded, session.Ref())
		case Folds(session):
			c.unfolded[session.Ref()] = true
		}
	}
}
