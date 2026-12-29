package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/internal/forge"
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

// Published reads the open pull request of line, checking that GitHub names
// the same repositories. The same answer supplies both sides.
func (f *Forge) Published(ctx context.Context, line vcs.State) (forge.Published, error) {
	if !f.Owns(line.RemoteURL) {
		return forge.Published{}, errors.New("the checkout is not of a GitHub repository")
	}
	tracked, ok, err := trackedOf(line)
	if err != nil {
		return forge.Published{}, err
	}
	if !ok {
		return forge.Published{}, errors.New("no branch is checked out")
	}
	headRepo := cmp.Or(repositoryOf(line.UpstreamRemote).path, tracked.repository.path)
	pr, err := f.linkedPull(ctx, tracked.repository, tracked.number, headRepo, tracked.branch)
	if err != nil {
		return forge.Published{}, err
	}
	if pr.Number < 1 || !strings.EqualFold(pr.Base.Repo.Name, tracked.repository.path) || pr.Base.Ref == "" || pr.Head.Ref == "" || pr.Head.Repo.Name == "" || pr.Base.SHA == "" || pr.Head.SHA == "" {
		return forge.Published{}, errors.New("GitHub did not confirm the repository and both versions of the pull request")
	}
	return forge.Published{
		ID: strconv.Itoa(pr.Number), Label: label(pr.Number), Noun: noun,
		Repository: pr.Base.Repo.Name, HeadRepository: pr.Head.Repo.Name,
		BaseLine: pr.Base.Ref, HeadLine: pr.Head.Ref, Base: pr.Base.SHA, Head: pr.Head.SHA,
	}, nil
}

func (f *Forge) linkedPull(ctx context.Context, repo repository, number int, headRepo, branch string) (pullVersions, error) {
	path := "repos/" + repo.path + "/pulls"
	args := []string{"api", "--hostname", repo.server(), "--method", "GET"}
	if number > 0 {
		args = append(args, path+"/"+strconv.Itoa(number))
	} else {
		owner, _, _ := strings.Cut(headRepo, "/")
		args = append(args, path, "-f", "state=open", "-f", "head="+owner+":"+branch, "-f", "per_page=2")
	}
	data, err := f.gh(ctx, args...)
	if err != nil {
		return pullVersions{}, fmt.Errorf("cannot read the pull request. Check gh authentication on the session host: %w", err)
	}
	if number > 0 {
		var pr pullVersions
		if json.Unmarshal(data, &pr) != nil || pr.Number != number {
			return pullVersions{}, errors.New("GitHub did not return the tracked pull request")
		}
		return pr, nil
	}
	var matches []pullVersions
	if err := json.Unmarshal(data, &matches); err != nil {
		return pullVersions{}, fmt.Errorf("decode GitHub pull requests: %w", err)
	}
	if len(matches) == 0 {
		return pullVersions{}, errors.New("no open pull request matches this branch. Check its upstream or compare uncommitted work")
	}
	if len(matches) > 1 {
		return pullVersions{}, errors.New("several open pull requests match this branch. Track one of them to review it")
	}
	pr := matches[0]
	if pr.State != "open" || pr.Head.Ref != branch || !strings.EqualFold(pr.Head.Repo.Name, headRepo) {
		return pullVersions{}, errors.New("the pull request's head does not match the branch's upstream repository and name")
	}
	return pr, nil
}
