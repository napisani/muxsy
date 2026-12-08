// Package project is the Enricher that adds a Session's project name and
// branch, read from the Git checkout of its first pane on its Host.
package project

import (
	"fmt"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/gitidentity"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Name is the Enricher's name.
const Name = "project"

// Enricher adds Metadata.Project and Metadata.Branch. It caches the project
// name in a session option, which the next launch hydrates at startup.
type Enricher struct{}

func New() *Enricher { return &Enricher{} }

func (*Enricher) Name() string { return Name }

func (e *Enricher) Enrich(in enrich.Input) (enrich.Enrichment, error) {
	ref := in.Session.Ref()
	sessionHost := in.Host
	cached, _ := sessionHost.SessionValue(ref.ID, metadata.ProjectKey)
	identity, ok, err := gitidentity.Read(in.Once, sessionHost, ref.ID)
	if err != nil {
		if cached == "" {
			return enrich.Enrichment{State: enrich.Failed}, err
		}
		return enrich.Enrichment{State: enrich.Stale, Apply: Apply(metadata.Result{Project: cached})}, err
	}
	if !ok {
		return enrich.Enrichment{State: enrich.Absent}, nil
	}
	var warning error
	if cached != identity.Project {
		if err := sessionHost.SetSessionValue(ref.ID, metadata.ProjectKey, identity.Project); err != nil {
			warning = fmt.Errorf("cache project name: %w", err)
		}
	}
	return enrich.Enrichment{State: enrich.Present, Apply: Apply(metadata.Result{Project: identity.Project, Branch: identity.Branch})}, warning
}

// Apply writes found's project and branch and leaves a field alone when it
// is empty, so a lookup that knows less than the row's own cache does not
// erase it. Both come from another Host's Git config, so control characters
// are removed.
func Apply(found metadata.Result) func(*snapshot.Session) {
	project, branch := snapshot.Printable(found.Project), snapshot.Printable(found.Branch)
	return func(row *snapshot.Session) {
		if project != "" {
			row.Metadata.Project = project
		}
		if branch != "" {
			row.Metadata.Branch = branch
		}
	}
}

var _ enrich.Enricher = (*Enricher)(nil)
