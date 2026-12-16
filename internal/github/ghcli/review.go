package ghcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/gitidentity"
	"github.com/napisani/muxsy/internal/vcs"
)

type pullSide struct {
	Ref  string
	SHA  string
	Repo struct {
		Name string `json:"full_name"`
	}
}

type pullVersions struct {
	Number     int
	State      string
	Base, Head pullSide
}

var githubRemote = regexp.MustCompile(`^(?:git@github\.com:|(?:https://|ssh://(?:git@)?)github\.com/)[A-Za-z0-9-]+/[A-Za-z0-9_.-]+/?$`)

func (client *Client) ResolvePullRequest(ctx context.Context, state vcs.State) (comparison.PullRequest, error) {
	// Do not disclose another forge's private repository and branch to GitHub.
	if !githubRemote.MatchString(state.RemoteURL) || (state.UpstreamRemote != "" && !githubRemote.MatchString(state.UpstreamRemote)) {
		return comparison.PullRequest{}, errors.New("PR review requires a GitHub.com checkout and upstream")
	}
	identity, ok, err := gitidentity.FromState(state)
	if err != nil {
		return comparison.PullRequest{}, err
	}
	if !ok {
		return comparison.PullRequest{}, errors.New("no pull request branch is checked out")
	}
	headRepo := identity.Repository
	if state.UpstreamRemote != "" {
		headRepo = gitidentity.RepositoryPath(state.UpstreamRemote)
	}
	_, branch, qualified := strings.Cut(identity.LookupBranch, ":")
	if !qualified {
		branch = identity.LookupBranch
	}
	pr, err := client.linkedPull(ctx, identity.Repository, identity.PRNumber, headRepo, branch)
	if err != nil {
		return comparison.PullRequest{}, err
	}
	if pr.Number < 1 || !strings.EqualFold(pr.Base.Repo.Name, identity.Repository) || pr.Base.Ref == "" || pr.Head.Ref == "" || pr.Head.Repo.Name == "" || pr.Base.SHA == "" || pr.Head.SHA == "" {
		return comparison.PullRequest{}, errors.New("GitHub did not confirm the repository and both PR revisions")
	}
	return comparison.PullRequest{
		Repository: pr.Base.Repo.Name, HeadRepository: pr.Head.Repo.Name, Number: pr.Number,
		BaseLine: pr.Base.Ref, HeadLine: pr.Head.Ref, Base: pr.Base.SHA, Head: pr.Head.SHA,
	}, nil
}

func (client *Client) linkedPull(ctx context.Context, repo string, number int, headRepo, branch string) (pullVersions, error) {
	path := "repos/" + repo + "/pulls"
	args := []string{"api", "--hostname", "github.com", "--method", "GET"}
	if number > 0 {
		args = append(args, path+"/"+strconv.Itoa(number))
	} else {
		owner, _, _ := strings.Cut(headRepo, "/")
		args = append(args, path, "-f", "state=open", "-f", "head="+owner+":"+branch, "-f", "per_page=2")
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	data, err := client.runner.Run(ctx, "gh", args...)
	if err != nil {
		return pullVersions{}, fmt.Errorf("cannot read the PR. Check gh authentication on the session host: %w", err)
	}
	if number > 0 {
		var pr pullVersions
		if json.Unmarshal(data, &pr) != nil || pr.Number != number {
			return pullVersions{}, errors.New("GitHub did not return the tracked PR")
		}
		return pr, nil
	}
	var matches []pullVersions
	if err := json.Unmarshal(data, &matches); err != nil {
		return pullVersions{}, fmt.Errorf("decode GitHub PRs: %w", err)
	}
	if len(matches) == 0 {
		return pullVersions{}, errors.New("no open PR matches this branch. Check its upstream or select Worktree")
	}
	if len(matches) > 1 {
		return pullVersions{}, errors.New("multiple open PRs match this branch. Track a specific PR to review it")
	}
	pr := matches[0]
	if pr.State != "open" || pr.Head.Ref != branch || !strings.EqualFold(pr.Head.Repo.Name, headRepo) {
		return pullVersions{}, errors.New("the PR head does not match the branch's upstream repository and name")
	}
	return pr, nil
}
