// Package github is GitHub as muxsy's forge, reached through the gh command. It
// is the only code that knows what GitHub calls things, how it addresses them
// and which refs it publishes.
package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

const noun = "pull request"

func (*Forge) Noun() string { return noun }

const commandTimeout = 5 * time.Second

// Forge asks GitHub with the gh command. Its calls name the repository, so
// they run on this host whichever host the checkout is on.
type Forge struct{ runner command.Runner }

func New(runner command.Runner) *Forge { return &Forge{runner: runner} }

var (
	_ forge.Forge    = (*Forge)(nil)
	_ forge.Parser   = (*Forge)(nil)
	_ forge.Heads    = (*Forge)(nil)
	_ forge.Comparer = (*Forge)(nil)
)

func (f *Forge) gh(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	return f.runner.Run(ctx, "gh", args...)
}

func (*Forge) Owns(remote string) bool { return repositoryOf(remote).hosted() }

const fields = "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,headRefOid,baseRefName"

// OfLine finds the pull request the line tracks, or else the one open from
// its branch. A checkout of the default branch is no one pull request's.
func (f *Forge) OfLine(ctx context.Context, line vcs.State) (forge.Review, error) {
	tracked, ok, err := trackedOf(line)
	if errors.Is(err, errElsewhere) {
		return forge.Review{}, nil
	}
	if err != nil || !ok {
		return forge.Review{}, err
	}
	if tracked.number > 0 {
		return f.byNumber(ctx, tracked.repository, tracked.number)
	}
	if tracked.onDefault {
		return forge.Review{}, nil
	}
	return f.byBranch(ctx, tracked)
}

type payload struct {
	HeadRepositoryOwner struct {
		Login string `json:"login"`
	} `json:"headRepositoryOwner"`
	Number            int           `json:"number"`
	Title             string        `json:"title"`
	URL               string        `json:"url"`
	State             string        `json:"state"`
	IsDraft           bool          `json:"isDraft"`
	ReviewDecision    string        `json:"reviewDecision"`
	StatusCheckRollup []checkRollup `json:"statusCheckRollup"`
	HeadRefName       string        `json:"headRefName"`
	HeadRefOid        string        `json:"headRefOid"`
	BaseRefName       string        `json:"baseRefName"`
	IsCrossRepository bool          `json:"isCrossRepository"`
}

func (f *Forge) byBranch(ctx context.Context, tracked tracked) (forge.Review, error) {
	output, err := f.gh(
		ctx,
		"pr", "list",
		"--repo", tracked.repository.onServer(),
		"--head", tracked.branch,
		"--state", "all",
		"--limit", "100",
		"--json", fields+",headRepositoryOwner,isCrossRepository",
	)
	if err != nil {
		return forge.Review{}, fmt.Errorf("gh pr list: %w", err)
	}
	var found, open []payload
	if err := json.Unmarshal(output, &found); err != nil {
		return forge.Review{}, fmt.Errorf("decode gh pr list: %w", err)
	}
	candidates := found[:0]
	for _, pr := range found {
		// Another fork may have a branch of the same name.
		if tracked.fork == "" && pr.IsCrossRepository || tracked.fork != "" && !strings.EqualFold(pr.HeadRepositoryOwner.Login, tracked.fork) {
			continue
		}
		candidates = append(candidates, pr)
		if strings.EqualFold(pr.State, "OPEN") {
			open = append(open, pr)
		}
	}
	switch {
	case len(open) > 1:
		return forge.Review{}, errors.New("several open pull requests match this branch")
	case len(open) == 1:
		return f.review(ctx, tracked.repository, open[0]), nil
	case len(candidates) > 0:
		return f.review(ctx, tracked.repository, candidates[0]), nil
	}
	return forge.Review{}, nil
}

func (f *Forge) byNumber(ctx context.Context, repository repository, number int) (forge.Review, error) {
	output, err := f.gh(ctx, "pr", "view", strconv.Itoa(number), "--repo", repository.onServer(), "--json", fields)
	if err != nil {
		return forge.Review{}, fmt.Errorf("gh pr view: %w", err)
	}
	var pr payload
	if err := json.Unmarshal(output, &pr); err != nil {
		return forge.Review{}, fmt.Errorf("decode gh pr view: %w", err)
	}
	if pr.Number != number || number < 1 {
		return forge.Review{}, errors.New("gh pr view returned a different pull request")
	}
	return f.review(ctx, repository, pr), nil
}

func (f *Forge) review(ctx context.Context, repository repository, pr payload) forge.Review {
	found := forge.Review{
		ID: strconv.Itoa(pr.Number), Label: label(pr.Number), Noun: noun, Title: pr.Title, URL: pr.URL,
		State: stateOf(pr.State, pr.IsDraft), Base: pr.BaseRefName, Verdict: verdictOf(pr.ReviewDecision), Head: pr.HeadRefOid,
	}
	found.Checks, found.Failing = checksOf(pr.StatusCheckRollup)
	if !found.Settled() {
		found.Stack = f.stack(ctx, repository, relation{Number: pr.Number, Head: pr.HeadRefName, Base: pr.BaseRefName})
		found.Comments = f.openComments(ctx, repository, pr.Number)
	}
	return found
}

const threadsQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){reviewThreads(first:100){nodes{isResolved}}}}}`

// openComments counts the conversations nobody has resolved, at most 100, and
// none when GitHub does not answer: the rest of the review is still worth
// showing.
func (f *Forge) openComments(ctx context.Context, repository repository, number int) int {
	owner, name, _ := strings.Cut(repository.path, "/")
	output, err := f.gh(ctx, "api", "graphql", "--hostname", repository.server(), "-f", "query="+threadsQuery,
		"-f", "owner="+owner, "-f", "name="+name, "-F", "number="+strconv.Itoa(number))
	if err != nil {
		return 0
	}
	var answer struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							IsResolved bool `json:"isResolved"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if json.Unmarshal(output, &answer) != nil {
		return 0
	}
	open := 0
	for _, thread := range answer.Data.Repository.PullRequest.ReviewThreads.Nodes {
		if !thread.IsResolved {
			open++
		}
	}
	return open
}

func label(number int) string { return "#" + strconv.Itoa(number) }

func stateOf(state string, draft bool) forge.State {
	switch strings.ToUpper(state) {
	case "MERGED":
		return forge.Merged
	case "CLOSED":
		return forge.Closed
	}
	if draft {
		return forge.Draft
	}
	return forge.Open
}

type relation struct {
	Number int    `json:"number"`
	Head   string `json:"headRefName"`
	Base   string `json:"baseRefName"`
	URL    string `json:"url"`
}

func (r relation) link() forge.Link { return forge.Link{Label: label(r.Number), URL: r.URL} }

func (f *Forge) stack(ctx context.Context, repository repository, selected relation) *forge.Stack {
	output, err := f.gh(
		ctx,
		"pr", "list",
		"--repo", repository.onServer(),
		"--state", "open",
		"--limit", "1000",
		"--json", "number,headRefName,baseRefName,url",
	)
	if err != nil {
		return nil
	}
	var relations []relation
	if json.Unmarshal(output, &relations) != nil {
		return nil
	}
	return stackOf(selected, relations)
}

// stackOf places selected among relations: a pull request that joins another's
// branch is above it.
func stackOf(selected relation, relations []relation) *forge.Stack {
	if selected.Head == "" {
		return nil
	}
	byHead := make(map[string]relation, len(relations)+1)
	for _, open := range relations {
		if open.Head != "" {
			byHead[open.Head] = open
		}
	}
	byHead[selected.Head] = selected

	position := 1
	bottom := selected
	var below forge.Link
	seen := map[string]bool{selected.Head: true}
	for {
		parent, found := byHead[bottom.Base]
		if !found || seen[parent.Head] {
			break
		}
		seen[parent.Head] = true
		if position == 1 {
			below = parent.link()
		}
		bottom = parent
		position++
	}

	children := make(map[string][]relation)
	for _, open := range byHead {
		children[open.Base] = append(children[open.Base], open)
	}
	total := stackDepth(bottom, children, make(map[string]bool))
	if total < 2 {
		return nil
	}
	stack := &forge.Stack{Position: position, Total: total, Root: strconv.Itoa(bottom.Number), Below: below}
	deepest := 0
	above := children[selected.Head]
	// They came from a map, which has no order to break a tie with.
	slices.SortFunc(above, func(a, b relation) int { return cmp.Compare(a.Number, b.Number) })
	for _, child := range above {
		if depth := stackDepth(child, children, map[string]bool{selected.Head: true}); depth > deepest {
			deepest, stack.Above = depth, child.link()
		}
	}
	return stack
}

func stackDepth(root relation, children map[string][]relation, visiting map[string]bool) int {
	if visiting[root.Head] {
		return 0
	}
	visiting[root.Head] = true
	defer delete(visiting, root.Head)
	depth := 1
	for _, child := range children[root.Head] {
		if candidate := 1 + stackDepth(child, children, visiting); candidate > depth {
			depth = candidate
		}
	}
	return depth
}

type checkRollup struct {
	// A check run has a name and a commit status a context.
	Name       string `json:"name"`
	Context    string `json:"context"`
	Conclusion string `json:"conclusion"`
	Status     string `json:"status"`
	State      string `json:"state"`
}

// checksOf is how checks stand together, and the names of those that failed.
func checksOf(checks []checkRollup) (forge.Checks, []string) {
	if len(checks) == 0 {
		return forge.NoChecks, nil
	}
	result := forge.ChecksPassing
	var failing []string
	for _, check := range checks {
		switch {
		case checkFailed(check):
			result = forge.ChecksFailing
			if name := cmp.Or(check.Name, check.Context); name != "" && !slices.Contains(failing, name) {
				failing = append(failing, name)
			}
		case checkPending(check) && result != forge.ChecksFailing:
			result = forge.ChecksPending
		}
	}
	slices.Sort(failing)
	return result, failing
}

func checkFailed(check checkRollup) bool {
	if state := strings.ToUpper(check.State); state == "FAILURE" || state == "ERROR" {
		return true
	}
	if check.Conclusion == "" {
		return false
	}
	switch strings.ToUpper(check.Conclusion) {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return false
	default:
		return true
	}
}

func checkPending(check checkRollup) bool {
	if state := strings.ToUpper(check.State); state != "" {
		return state != "SUCCESS" && state != "FAILURE" && state != "ERROR"
	}
	return check.Conclusion == ""
}

func verdictOf(decision string) forge.Verdict {
	switch strings.ToUpper(decision) {
	case "APPROVED":
		return forge.Approved
	case "CHANGES_REQUESTED":
		return forge.ChangesRequested
	case "REVIEW_REQUIRED":
		return forge.ReviewNeeded
	}
	return forge.NoVerdict
}

// Head is what checking out a pull request needs. A fork's address takes the
// scheme of remote's, so it authenticates as remote does.
func (f *Forge) Head(ctx context.Context, remote, id string) (forge.Head, error) {
	repository := repositoryOf(remote)
	output, err := f.gh(ctx, "pr", "view", id, "--repo", repository.onServer(), "--json", "number,headRefName,baseRefName,headRepositoryOwner,headRepository,isCrossRepository")
	if err != nil {
		return forge.Head{}, fmt.Errorf("gh pr view: %w", err)
	}
	var pr struct {
		payload
		HeadRepository struct {
			Name string `json:"name"`
		} `json:"headRepository"`
	}
	if err := json.Unmarshal(output, &pr); err != nil {
		return forge.Head{}, fmt.Errorf("decode gh pr view: %w", err)
	}
	if strconv.Itoa(pr.Number) != id || pr.HeadRefName == "" {
		return forge.Head{}, fmt.Errorf("gh pr view returned no pull request %s", id)
	}
	head := forge.Head{
		Name: noun + " " + label(pr.Number), Slug: "pr-" + id,
		Head: vcs.Head{Line: pr.HeadRefName, RemoteURL: remote, Base: pr.BaseRefName, Ref: pullRef(pr.Number)},
	}
	if pr.IsCrossRepository {
		head.Fork, head.Owner = true, pr.HeadRepositoryOwner.Login
		head.RemoteURL = repository.sibling(pr.HeadRepositoryOwner.Login + "/" + cmp.Or(pr.HeadRepository.Name, repository.name()))
	}
	return head, nil
}
