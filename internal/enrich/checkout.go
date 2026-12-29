package enrich

import (
	"github.com/napisani/muxsy/internal/vcs"
)

type checkoutRead struct {
	state vcs.State
	ok    bool
}

// Checkout is the source-control state of the Session's checkout, read once
// for all the Enrichers of a lookup. It reports false for a Session in no
// checkout, or one whose line or repository is not known.
func (in Input) Checkout() (vcs.State, bool, error) {
	got, err := Shared(in.Once, "checkout", func() (checkoutRead, error) {
		state, ok, err := in.Host.CheckoutState(in.Session.Ref().ID)
		known := ok && err == nil && state.Line != "" && vcs.RepoName(state.RemoteURL) != ""
		return checkoutRead{state, known}, err
	})
	return got.state, got.ok, err
}
