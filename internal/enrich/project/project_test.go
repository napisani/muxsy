package project

import (
	"context"
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/enrichtest"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

func fixture(facts vcs.State) (*Enricher, *enrichtest.Host) {
	h := enrichtest.NewHost(facts)
	return New(), h
}

// applied is the row after the Enrichment is written into one that starts as row.
func applied(enrichment enrich.Enrichment, row snapshot.Session) snapshot.Session {
	if enrichment.Apply != nil {
		enrichment.Apply(&row)
	}
	return row
}

func TestEnrichAddsTheProjectAndBranchAndCachesTheProject(t *testing.T) {
	e, h := fixture(vcs.State{RemoteURL: "git@github.com:loancrate/loancrate.git", Line: "nick/cache-lifecycle"})
	enrichment, err := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$2")})
	if err != nil || enrichment.State != enrich.Present {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
	got := applied(enrichment, enrichtest.Row("$2")).Metadata
	if got.Project != "loancrate" || got.Line != "nick/cache-lifecycle" || got.Review.Found() {
		t.Fatalf("metadata=%+v: it must add the project and branch and nothing else", got)
	}
	if h.Options[metadata.ProjectKey] != "loancrate" {
		t.Fatalf("project cache=%q", h.Options[metadata.ProjectKey])
	}
}

func TestEnrichDoesNotRewriteAnUnchangedProjectCache(t *testing.T) {
	e, h := fixture(vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "main"})
	h.Options[metadata.ProjectKey] = "r"
	if _, err := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$1")}); err != nil || len(h.Sets) != 0 {
		t.Fatalf("err=%v sets=%v", err, h.Sets)
	}
}

func TestACacheWriteFailureIsAWarningThatKeepsTheAnswer(t *testing.T) {
	e, h := fixture(vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "main"})
	h.SetErr = errors.New("tmux failed")
	enrichment, err := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$1")})
	if !errors.Is(err, h.SetErr) {
		t.Fatalf("err=%v, want a cache warning", err)
	}
	if enrichment.State != enrich.Present || applied(enrichment, enrichtest.Row("$1")).Metadata.Project != "r" {
		t.Fatalf("enrichment=%+v: the answer must survive the failed cache write", enrichment)
	}
}

func TestEnrichSaysAbsentForASessionOutsideAnyCheckout(t *testing.T) {
	e, h := fixture(vcs.State{})
	h.FactsOK = false
	enrichment, err := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$1")})
	if err != nil || enrichment.State != enrich.Absent || enrichment.Apply != nil {
		t.Fatalf("enrichment=%+v err=%v", enrichment, err)
	}
}

func TestAnUnreadableCheckoutKeepsTheCachedProjectAsStaleOrFails(t *testing.T) {
	unreachable := errors.New("cannot reach supermicro")
	e, h := fixture(vcs.State{})
	h.FactsErr = unreachable
	enrichment, err := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$3")})
	if !errors.Is(err, unreachable) || enrichment.State != enrich.Failed || enrichment.Apply != nil {
		t.Fatalf("no cache: enrichment=%+v err=%v", enrichment, err)
	}
	h.Options[metadata.ProjectKey] = "cached"
	enrichment, err = e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$3")})
	if !errors.Is(err, unreachable) || enrichment.State != enrich.Stale || applied(enrichment, enrichtest.Row("$3")).Metadata.Project != "cached" {
		t.Fatalf("with cache: enrichment=%+v err=%v", enrichment, err)
	}
}

func TestApplyLeavesWhatItDoesNotKnowAndRemovesControlCharacters(t *testing.T) {
	e, h := fixture(vcs.State{RemoteURL: "git@github.com:o/r.git", Line: "feat\x1b[31m"})
	enrichment, _ := e.Enrich(context.Background(), enrich.Input{Host: h, Session: enrichtest.Row("$1")})
	if got := applied(enrichment, enrichtest.Row("$1")).Metadata.Line; got != "feat[31m" {
		t.Fatalf("branch=%q: control characters from another Host must go", got)
	}
	// A project-only answer keeps the row's branch.
	row := enrichtest.Row("$1")
	row.Metadata = metadata.Result{Line: "kept"}
	if got := applied(enrich.Enrichment{State: enrich.Stale, Apply: Apply(metadata.Result{Project: "cached"})}, row).Metadata; got.Project != "cached" || got.Line != "kept" {
		t.Fatalf("metadata=%+v", got)
	}
}
