package core

import "github.com/napisani/muxsy/internal/ui/present"

// tabs are the Categories the daemon lists, in order: the first is the
// default for a Session without one, and cycling wraps around.
type tabs struct{ names []string }

// newTabs takes the daemon's list, which init.lua's checks already passed;
// an empty one leaves a single unnamed tab.
func newTabs(names []string) tabs {
	if len(names) == 0 {
		return tabs{names: []string{""}}
	}
	return tabs{names: append([]string(nil), names...)}
}

func (t tabs) Names() []string             { return append([]string(nil), t.names...) }
func (t tabs) Resolve(value string) string { return t.names[t.Index(value)] }

// Index is the position of the tab named value, ignoring case; an unknown
// name is the default's.
func (t tabs) Index(value string) int {
	return present.CategoryIndex(t.names, value)
}

func (t tabs) Next(value string, delta int) string {
	return t.names[(t.Index(value)+delta+len(t.names))%len(t.names)]
}
