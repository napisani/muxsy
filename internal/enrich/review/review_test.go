package review

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/enrichtest"
	"github.com/napisani/muxsy/internal/enrich/project"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/forge/forgetest"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/vcs"
)

var fixedNow = time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)

func on(line string) vcs.State {
	return vcs.State{RemoteURL: forgetest.Remote, Line: line, DefaultLine: "main"}
}

// fixture is an Enricher of a host that hosts merge requests, and a Session
// on checkout.
func fixture(checkout vcs.State) (*Enricher, *forgetest.Elsewhere, *enrichtest.Host) {
	host := &forgetest.Elsewhere{Review: forgetest.MergeRequest()}
	e := New(forge.Set{host})
	e.now = func() time.Time { return fixedNow }
	return e, host, enrichtest.NewHost(checkout)
}

func lookup(e *Enricher, h *enrichtest.Host, force bool) (enrich.Enrichment, error) {
	return e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$1"), Force: force})
}

// shown is the review the Enrichment writes into a row that had one.
func shown(enrichment enrich.Enrichment) forge.Review {
	row := enrichtest.Row("$1")
	row.Metadata.Review = forge.Review{ID: "earlier"}
	if enrichment.Apply != nil {
		enrichment.Apply(&row)
	}
	return row.Metadata.Review
}

func seed(h *enrichtest.Host, checkout vcs.State, age time.Duration) {
	_ = metadata.SaveRecord(h, "$1", metadata.NewRecord(checkout, fixedNow.Add(-age), forge.Review{ID: "10"}))
}

func TestAReviewIsFoundCachedAndShownAsItsHostWritesIt(t *testing.T) {
	e, host, h := fixture(on("fix"))
	for range 2 {
		found, err := lookup(e, h, false)
		if err != nil || found.State != enrich.Present || !reflect.DeepEqual(shown(found), forgetest.MergeRequest()) {
			t.Fatalf("enrichment=%+v err=%v", found, err)
		}
	}
	if len(host.Asked) != 1 || host.Asked[0] != on("fix") {
		t.Fatalf("asked %+v", host.Asked)
	}
	cached, ok := metadata.LoadRecord(h, "$1")
	if !ok || !reflect.DeepEqual(cached, metadata.NewRecord(on("fix"), fixedNow, forgetest.MergeRequest())) {
		t.Fatalf("cached %+v", cached)
	}
}

func TestALineWithNoReviewIsRememberedToo(t *testing.T) {
	e, host, h := fixture(on("fix"))
	host.Review = forge.Review{}
	for range 2 {
		if found, err := lookup(e, h, false); err != nil || found.State != enrich.Absent || shown(found).Found() {
			t.Fatalf("enrichment=%+v err=%v", found, err)
		}
	}
	if len(host.Asked) != 1 {
		t.Fatalf("asked %d times", len(host.Asked))
	}
}

func TestACachedAnswerIsAskedForAgainWhenItMayBeWrong(t *testing.T) {
	tracking := on("fix")
	tracking.UpstreamRef = "refs/anything/3"
	for name, test := range map[string]struct {
		cached vcs.State
		age    time.Duration
		force  bool
	}{
		"expired":                {on("fix"), 16 * time.Minute, false},
		"another line":           {on("old"), 0, false},
		"another repository":     {vcs.State{RemoteURL: "https://forge.example/team/old.git", Line: "fix", DefaultLine: "main"}, 0, false},
		"another server's":       {vcs.State{RemoteURL: "https://github.com/team/app.git", Line: "fix", DefaultLine: "main"}, 0, false},
		"tracking something new": {tracking, 0, false},
		"asked for by a person":  {on("fix"), 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			e, host, h := fixture(on("fix"))
			seed(h, test.cached, test.age)
			if found, err := lookup(e, h, test.force); err != nil || len(host.Asked) != 1 || shown(found).ID != "88" {
				t.Fatalf("enrichment=%+v asked=%d err=%v", found, len(host.Asked), err)
			}
		})
	}
}

func TestAHostThatCannotBeReachedLeavesOnlyThisLinesAnswer(t *testing.T) {
	e, host, h := fixture(on("fix"))
	host.Err = forgetest.ErrOffline
	seed(h, on("fix"), time.Hour)
	if found, err := lookup(e, h, false); !errors.Is(err, host.Err) || found.State != enrich.Stale || shown(found).ID != "10" {
		t.Fatalf("this line's: %+v %v", found, err)
	}
	seed(h, on("old"), 0)
	if found, err := lookup(e, h, false); !errors.Is(err, host.Err) || found.State != enrich.Failed || shown(found).Found() {
		t.Fatalf("another line's stood in: %+v %v", found, err)
	}
}

func TestASessionThatLeftItsCheckoutKeepsWhatWasKnown(t *testing.T) {
	e, host, h := fixture(vcs.State{})
	h.FactsOK = false
	if found, err := lookup(e, h, false); err != nil || found.State != enrich.Absent || found.Apply != nil {
		t.Fatalf("nothing cached: %+v %v", found, err)
	}
	seed(h, on("fix"), time.Hour)
	if found, err := lookup(e, h, false); err != nil || found.State != enrich.Present || shown(found).ID != "10" || len(host.Asked) != 0 {
		t.Fatalf("%+v %v", found, err)
	}
	h.FactsErr = errors.New("cannot reach supermicro")
	if found, err := lookup(e, h, false); !errors.Is(err, h.FactsErr) || found.State != enrich.Failed || found.Apply != nil {
		t.Fatalf("an unreachable host: %+v %v", found, err)
	}
}

func TestACacheWriteFailureIsAWarningThatDoesNotHideTheAnswer(t *testing.T) {
	e, _, h := fixture(on("fix"))
	h.SetErr = errors.New("disk full")
	if found, err := lookup(e, h, false); !errors.Is(err, h.SetErr) || found.State != enrich.Present || shown(found).ID != "88" {
		t.Fatalf("%+v %v", found, err)
	}
}

func TestAReviewsTextHasNoControlCharacters(t *testing.T) {
	e, host, h := fixture(on("fix"))
	host.Review.Title, host.Review.Label = "fix\x1b[2Jit", "!\x078"
	found, _ := lookup(e, h, false)
	if got := shown(found); got.Title != "fix[2Jit" || got.Label != "!8" {
		t.Fatalf("%+v", got)
	}
}

func TestTheEnrichersReadTheCheckoutOnceBetweenThem(t *testing.T) {
	e, _, h := fixture(on("fix"))
	row, _ := enrich.Lookup(context.Background(), enrichtest.Row("$1"), h, false, []enrich.Enricher{project.New(), e})
	if h.FactsCalls != 1 || row.Metadata.Project != "app" || row.Metadata.Line != "fix" || row.Metadata.Review.ID != "88" {
		t.Fatalf("read %d times: %+v", h.FactsCalls, row.Metadata)
	}
}
