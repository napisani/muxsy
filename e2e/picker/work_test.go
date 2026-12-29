package picker_test

import (
	"testing"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestTheRowAndPreviewShowTheReviewAndTheWorkOnlyHere(t *testing.T) {
	t.Parallel()
	for _, host := range sandbox.ReviewHosts() {
		t.Run(host.Host, func(t *testing.T) {
			t.Parallel()
			s, term, root := repoWorld(t)
			s.WorkUnderReview(root, host)
			s.Tmux("new-session", "-d", "-s", "fixer-of-failed-payments", "-c", root)
			pick(term)
			term.Type("fixer")
			term.Expect(host.Label + " C✗ R! ↑1 ±1")
			term.Expect("1 file edited · 1 commit not pushed")
			term.Expect("Failing: unit")
			term.Press("Escape")
			term.Expect("NORMAL")
			term.Type("o")
			term.Expect("Opened the review")
			if opened := s.OpenedPage(); opened != host.URL {
				t.Fatalf("the browser was given %q", opened)
			}
		})
	}
}
