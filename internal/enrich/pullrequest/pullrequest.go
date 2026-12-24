// Package pullrequest is the Enricher that adds a Session's pull request, with
// its checks, review state and position in a stack, looked up through GitHub.
package pullrequest

import (
	"fmt"
	"time"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/github"
	"github.com/napisani/muxsy/internal/gitidentity"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Name is the Enricher's name.
const Name = "pullrequest"

const defaultTTL = 15 * time.Minute

// Enricher adds Metadata.PullRequest. A lookup is cached in a session option as
// a metadata.Record, which stays valid for the TTL while the Session's Git
// identity is unchanged; the next launch hydrates it at startup.
type Enricher struct {
	github github.PullRequestFinder
	now    func() time.Time
	ttl    time.Duration
}

// New returns the Enricher asking finder for pull requests.
func New(finder github.PullRequestFinder) *Enricher {
	return &Enricher{github: finder, now: time.Now, ttl: defaultTTL}
}

func (*Enricher) Name() string { return Name }

// Enrich keeps a matching cached answer when GitHub is unavailable, as stale.
func (e *Enricher) Enrich(in enrich.Input) (enrich.Enrichment, error) {
	ref := in.Session.Ref()
	sessionHost := in.Host
	cached, cachedOK := metadata.LoadRecord(sessionHost, ref.ID)
	identity, ok, err := gitidentity.Read(in.Once, sessionHost, ref.ID)
	if err != nil {
		return enrich.Enrichment{State: enrich.Failed}, err
	}
	if !ok {
		if cachedOK {
			return answer(present(cached.Found), cached.PullRequest()), nil
		}
		return enrich.Enrichment{State: enrich.Absent}, nil
	}

	sameIdentity := cachedOK && cached.Repository == identity.Repository && cached.Branch == identity.Branch &&
		cached.PRNumber == identity.PRNumber &&
		(cached.LookupBranch == identity.LookupBranch || cached.LookupBranch == "" && identity.PRNumber == 0 && identity.LookupBranch == identity.Branch)
	now := e.now()
	if fresh := sameIdentity && cached.Schema == metadata.CacheSchema && now.Sub(cached.CheckedAt) < e.ttl; !in.Force && fresh {
		return answer(present(cached.Found), cached.PullRequest()), nil
	}

	var found github.PullRequest
	switch {
	case identity.PRNumber > 0:
		found, err = e.github.FindPullRequestByNumber(identity.Repository, identity.PRNumber)
	case !identity.OnDefault:
		found, err = e.github.FindPullRequest(identity.Repository, identity.LookupBranch)
	}
	if err != nil {
		warning := fmt.Errorf("refresh GitHub metadata: %w", err)
		if sameIdentity {
			return answer(enrich.Stale, cached.PullRequest()), warning
		}
		// The cached record belongs to another identity. An Apply that clears the
		// pull request keeps the Core from restoring the row's earlier answer,
		// which was for the branch this Session used to be on.
		return enrich.Enrichment{State: enrich.Failed, Apply: clearPullRequest}, warning
	}
	record := metadata.NewRecord(identity.Repository, identity.Branch, identity.PRNumber, identity.LookupBranch, now, found)
	var warning error
	if err := metadata.SaveRecord(sessionHost, ref.ID, record); err != nil {
		warning = fmt.Errorf("cache pull request: %w", err)
	}
	return answer(present(found.Found), found), warning
}

func present(found bool) enrich.State {
	if found {
		return enrich.Present
	}
	return enrich.Absent
}

func answer(state enrich.State, pr github.PullRequest) enrich.Enrichment {
	return enrich.Enrichment{State: state, Apply: Apply(metadata.Result{PullRequest: pr})}
}

// Apply replaces the row's pull request with found's, including with none.
// The title can come from another Host's cache, so control characters are
// removed.
func Apply(found metadata.Result) func(*snapshot.Session) {
	pr := found.PullRequest
	pr.Title = snapshot.Printable(pr.Title)
	return func(row *snapshot.Session) { row.Metadata.PullRequest = pr }
}

var clearPullRequest = Apply(metadata.Result{})

var _ enrich.Enricher = (*Enricher)(nil)
