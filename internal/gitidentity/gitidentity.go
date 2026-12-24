// Package gitidentity turns the Git state of a Session's first pane into the
// repository, project, branch and pull-request reference that Enrichers look up.
package gitidentity

import (
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/enrich"
)

// Facts reads the raw Git state of a Session on its Host. host.Host is one.
type Facts interface {
	CheckoutState(id string) (vcs.State, bool, error)
}

// Identity is what a Session's checkout says about where it came from.
type Identity struct {
	// Project is the repository's name, such as "muxsy".
	Project string
	// Repository is the owner and name, such as "napisani/muxsy".
	Repository string
	Branch     string
	// PRNumber is set when the branch tracks a pull request ref directly.
	PRNumber int
	// LookupBranch is the branch to search pull requests by; "owner:branch"
	// for a branch tracked on a fork.
	LookupBranch string
	// OnDefault is a checkout of the repository's default branch, which is no
	// one pull request's.
	OnDefault bool
}

// onceKey names the shared read in a lookup's Once.
const onceKey = "gitidentity"

type read struct {
	identity Identity
	ok       bool
}

// Read interprets the Git state of Session id. It reports false for a Session
// that is not in a checkout with an origin and a branch, and an error when the
// state cannot be read, including when the Host is unreachable.
//
// once is the lookup's shared memo (enrich.Input.Once), so every Enricher of a
// lookup that asks reads the Git state once. A nil once reads every time.
func Read(once *enrich.Once, facts Facts, id string) (Identity, bool, error) {
	got, err := enrich.Shared(once, onceKey, func() (read, error) {
		identity, ok, err := interpret(facts, id)
		return read{identity, ok}, err
	})
	return got.identity, got.ok, err
}

func interpret(facts Facts, id string) (Identity, bool, error) {
	raw, ok, err := facts.CheckoutState(id)
	if err != nil {
		if ok {
			return Identity{}, false, fmt.Errorf("read Git upstream: %w", err)
		}
		return Identity{}, false, fmt.Errorf("read Git state: %w", err)
	}
	if !ok {
		return Identity{}, false, nil
	}
	return FromState(raw)
}

// FromState interprets the selected checkout independently of a session's first pane.
func FromState(raw vcs.State) (Identity, bool, error) {
	repository := RepositoryPath(raw.RemoteURL)
	project := RepositoryName(repository)
	if project == "" || repository == "" || raw.Line == "" {
		return Identity{}, false, nil
	}
	current := Identity{Project: project, Repository: repository, Branch: raw.Line, LookupBranch: raw.Line, OnDefault: raw.Line == raw.DefaultLine}
	ref := raw.UpstreamRef
	if strings.HasPrefix(ref, "refs/pull/") && strings.HasSuffix(ref, "/head") {
		number, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(ref, "refs/pull/"), "/head"))
		if err != nil || number <= 0 {
			return Identity{}, false, fmt.Errorf("invalid Git pull-request reference")
		}
		current.PRNumber = number
		if raw.UpstreamRemote != "" {
			current.Repository = RepositoryPath(raw.UpstreamRemote)
			current.Project = RepositoryName(current.Repository)
		}
	} else if strings.HasPrefix(ref, "refs/heads/") {
		current.LookupBranch = strings.TrimPrefix(ref, "refs/heads/")
		upstreamRepo := RepositoryPath(raw.UpstreamRemote)
		if upstreamRepo != "" && upstreamRepo != repository {
			current.LookupBranch = strings.Split(upstreamRepo, "/")[0] + ":" + current.LookupBranch
		}
	}
	return current, true, nil
}

// RepositoryName is the last element of an owner/name repository path.
func RepositoryName(repository string) string { return path.Base(repository) }

// RepositoryPath is the "owner/name" of a Git remote URL in https, ssh or scp
// form, or empty when it has no such path.
func RepositoryPath(remote string) string {
	remote = strings.TrimSpace(remote)
	if !strings.Contains(remote, "://") {
		if colon := strings.Index(remote, ":"); colon >= 0 && strings.Contains(remote[:colon], "@") {
			remote = remote[colon+1:]
		}
	} else if parsed, err := url.Parse(remote); err == nil && parsed.Host != "" {
		remote = parsed.Path
	}
	remote = strings.TrimSuffix(strings.Trim(remote, "/"), ".git")
	parts := strings.Split(remote, "/")
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[len(parts)-2:], "/")
}
