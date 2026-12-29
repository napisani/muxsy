package enrich_test

import (
	"context"
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/enrich/enrichtest"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

// fake answers with enrichment and err, reading the Git state through the
// lookup's shared reads.
type fake struct {
	name       string
	enrichment enrich.Enrichment
	err        error
}

func (f fake) Name() string { return f.name }

func (f fake) Enrich(_ context.Context, in enrich.Input) (enrich.Enrichment, error) {
	_, _ = enrich.Shared(in.Once, "git", func() (bool, error) {
		_, found, err := in.Host.CheckoutState(in.Session.ID)
		return found, err
	})
	return f.enrichment, f.err
}

func TestALookupAppliesEachAnswerAndOneFailureLeavesTheOthersAlone(t *testing.T) {
	h := enrichtest.NewHost(vcs.State{})
	failure := errors.New("gh is down")
	setProject := func(row *snapshot.Session) { row.Metadata.Project = "muxsy" }
	setBranch := func(row *snapshot.Session) { row.Metadata.Line = "main" }
	row := enrichtest.Row("$1")
	row.Metadata = metadata.Result{Line: "old"}
	got, results := enrich.Lookup(context.Background(), row, h, true, []enrich.Enricher{
		fake{name: "project", enrichment: enrich.Enrichment{State: enrich.Present, Apply: setProject}},
		fake{name: "pr", enrichment: enrich.Enrichment{State: enrich.Failed}, err: failure},
		fake{name: "branch", enrichment: enrich.Enrichment{State: enrich.Present, Apply: setBranch}},
	})
	if got.Metadata.Project != "muxsy" || got.Metadata.Line != "main" {
		t.Fatalf("metadata=%+v", got.Metadata)
	}
	if len(results) != 3 || results[1].Name != "pr" || !errors.Is(results[1].Err, failure) || results[0].Err != nil {
		t.Fatalf("results=%+v", results)
	}
	if h.FactsCalls != 1 {
		t.Fatalf("the Git state was read %d times in one lookup, want 1", h.FactsCalls)
	}
}
