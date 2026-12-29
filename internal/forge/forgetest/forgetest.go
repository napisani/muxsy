// Package forgetest holds what every forge.Forge is held to, and a Forge that
// is not GitHub, for the tests of code that must not care which it has.
package forgetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

// Contract checks a forge whose repository at remote has a review with label.
// other is a repository it does not host.
func Contract(t *testing.T, hosted forge.Forge, remote, other, label string) {
	t.Helper()
	if !hosted.Owns(remote) {
		t.Errorf("it does not own %s", remote)
	}
	if heads, ok := hosted.(forge.Heads); ok && heads.Noun() == "" {
		t.Error("it has no word for a review to check out")
	}
	for _, foreign := range []string{other, "", "not an address"} {
		if hosted.Owns(foreign) {
			t.Errorf("it owns %q", foreign)
		}
	}
	if found, err := hosted.OfLine(t.Context(), vcs.State{RemoteURL: remote}); err != nil || found.Found() {
		t.Errorf("a checkout of no line: %+v %v", found, err)
	}
	if found, err := hosted.OfLine(t.Context(), vcs.State{RemoteURL: remote, Line: "main", DefaultLine: "main"}); err != nil || found.Found() {
		t.Errorf("the default line has no one review: %+v %v", found, err)
	}
	if parser, ok := hosted.(forge.Parser); ok {
		id, err := parser.Parse(" "+label+" ", remote)
		if err != nil || id == "" {
			t.Errorf("its own label %q names %q: %v", label, id, err)
		}
		for _, text := range []string{"", "nonsense", "https://elsewhere.example/a/b/1"} {
			if id, err := parser.Parse(text, remote); err == nil {
				t.Errorf("%q names %q", text, id)
			}
		}
	}
}

// Remote is a repository Elsewhere hosts.
const Remote = "https://forge.example/team/app.git"

// Elsewhere is a forge that shares no word with GitHub: its reviews are
// !88 merge requests, and it can do nothing but find them.
type Elsewhere struct {
	Review forge.Review
	Err    error
	Asked  []vcs.State
}

// MergeRequest is a review as Elsewhere has it.
func MergeRequest() forge.Review {
	return forge.Review{
		ID: "88", Label: "!88", Noun: "merge request", Title: "Retry a failed payment", URL: "https://forge.example/team/app/88",
		State: forge.Open, Base: "main", Verdict: forge.ReviewNeeded, Checks: forge.ChecksPassing,
	}
}

func (*Elsewhere) Owns(remote string) bool {
	return strings.HasPrefix(remote, "https://forge.example/")
}

func (e *Elsewhere) OfLine(_ context.Context, line vcs.State) (forge.Review, error) {
	if line.Line == "" || line.Line == line.DefaultLine {
		return forge.Review{}, nil
	}
	e.Asked = append(e.Asked, line)
	return e.Review, e.Err
}

// ErrOffline is a forge that cannot be reached.
var ErrOffline = errors.New("offline")
