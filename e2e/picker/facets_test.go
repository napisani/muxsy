package picker_test

import (
	"testing"
	"time"
)

// L labels a session, and the filter menu narrows the list to it, which the
// next launch remembers.
func TestASessionIsLabelledAndFilteredToByItsLabel(t *testing.T) {
	t.Parallel()
	s, term := world(t)
	pick(term)
	term.Type("alpha")
	term.Press("Escape")
	term.Type("L")
	term.Expect("key= removes")
	term.Type("area=web")
	term.Press("Enter")
	term.Expect("Labelled area=web")
	term.Type("f")
	term.Expect("Filter · group by: none")
	term.Expect("area")
	// Host comes first; the label's value is the next choice after it.
	term.Type("j")
	term.Press("Space")
	term.Press("Escape")
	term.Expect("area=web ·")
	s.Eventually(5*time.Second, func() (bool, string) {
		settings, err := s.Client().UIGet(t.Context(), "picker")
		return err == nil && settings["sessions_filter"] == `{"area":["web"]}`, "waiting for the filter to be saved: " + settings["sessions_filter"]
	})
}
