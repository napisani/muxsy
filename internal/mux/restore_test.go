package mux_test

import (
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

// Layouts are restored only on a multiplexer that can rebuild them and pin
// them to a run of its server, and that does not restore them itself.
func TestOnlyAMultiplexerThatCanRebuildAndPinALayoutIsRestorable(t *testing.T) {
	full := mux.Caps{Sessions: true, Split: true, BootID: true}
	for name, c := range map[string]struct {
		caps       mux.Caps
		restorable bool
	}{
		"sessions, splits and a boot id": {full, true},
		"restores itself":                {mux.Caps{Sessions: true, Split: true, BootID: true, RestoresItself: true}, false},
		"no boot id":                     {mux.Caps{Sessions: true, Split: true}, false},
		"no splits":                      {mux.Caps{Sessions: true, BootID: true}, false},
	} {
		backend := muxtest.New()
		backend.Supports = c.caps
		err := mux.Restorable(backend)
		var unsupported mux.ErrUnsupported
		if c.restorable != (err == nil) || (err != nil && (!errors.As(err, &unsupported) || unsupported.Why == "")) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
