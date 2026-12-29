// Package project is the Enricher that adds a Session's project name and
// line, read from the checkout of its first pane on its Host.
package project

import (
	"context"
	"fmt"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

// Name is the Enricher's name.
const Name = "project"

// Enricher adds Metadata.Project and Metadata.Line. It caches the project
// name in a session option, which the next launch hydrates at startup.
type Enricher struct{}

func New() *Enricher { return &Enricher{} }

func (*Enricher) Name() string { return Name }

func (e *Enricher) Enrich(_ context.Context, in enrich.Input) (enrich.Enrichment, error) {
	ref := in.Session.Ref()
	sessionHost := in.Host
	cached, _ := sessionHost.SessionValue(ref.ID, metadata.ProjectKey)
	checkout, ok, err := in.Checkout()
	if err != nil {
		if cached == "" {
			return enrich.Enrichment{State: enrich.Failed}, err
		}
		return enrich.Enrichment{State: enrich.Stale, Apply: Apply(metadata.Result{Project: cached})}, err
	}
	if !ok {
		return enrich.Enrichment{State: enrich.Absent}, nil
	}
	project := vcs.RepoName(checkout.RemoteURL)
	var warning error
	if cached != project {
		if err := sessionHost.SetSessionValue(ref.ID, metadata.ProjectKey, project); err != nil {
			warning = fmt.Errorf("cache project name: %w", err)
		}
	}
	return enrich.Enrichment{State: enrich.Present, Apply: Apply(metadata.Result{Project: project, Line: checkout.Line})}, warning
}

// Apply writes found's project and line and leaves a field alone when it
// is empty, so a lookup that knows less than the row's own cache does not
// erase it. Both come from another Host's repository, so control characters
// are removed.
func Apply(found metadata.Result) func(*snapshot.Session) {
	project, line := snapshot.Printable(found.Project), snapshot.Printable(found.Line)
	return func(row *snapshot.Session) {
		if project != "" {
			row.Metadata.Project = project
		}
		if line != "" {
			row.Metadata.Line = line
		}
	}
}

var _ enrich.Enricher = (*Enricher)(nil)
