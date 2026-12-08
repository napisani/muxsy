package worktrees

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/gitidentity"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
)

// ErrBadSource means the branch or pull request cannot name this repo's source.
var ErrBadSource = errors.New("invalid checkout source")

type sourceTip struct {
	vcs.SourceTip
	pr vcs.PullRequest
}

func (source sourceTip) forkPR() int {
	if source.pr.Fork {
		return source.pr.Number
	}
	return 0
}

func (m *Manager) source(ctx context.Context, repo Repo, input api.CheckoutSource) (sourceTip, error) {
	branch, pull := strings.TrimSpace(input.Branch), strings.TrimSpace(input.PullRequest)
	if (branch == "") == (pull == "") {
		return sourceTip{}, fmt.Errorf("give one branch or pull request: %w", ErrBadSource)
	}
	if branch != "" {
		tip, err := m.deps.VCS.SourceTip(ctx, repo.Root, vcs.Source{Branch: branch})
		return sourceTip{SourceTip: tip}, err
	}
	number, err := prNumber(pull, repo.Identity.RemoteURL)
	if err != nil {
		return sourceTip{}, err
	}
	repository := gitidentity.RepositoryPath(repo.Identity.RemoteURL)
	if repository == "" {
		return sourceTip{}, fmt.Errorf("the repo needs an origin to resolve pull request %d: %w", number, ErrBadSource)
	}
	pr, err := m.deps.Forge.PullRequestCheckout(repo.Identity.RemoteURL, repository, number)
	if err != nil {
		return sourceTip{}, fmt.Errorf("pull request %d: %w", number, err)
	}
	tip, err := m.deps.VCS.SourceTip(ctx, repo.Root, vcs.Source{PullRequest: number})
	return sourceTip{SourceTip: tip, pr: pr}, err
}

func prNumber(text, origin string) (int, error) {
	if number, err := strconv.Atoi(strings.TrimPrefix(text, "#")); err == nil && number > 0 {
		return number, nil
	}
	link, err := url.Parse(text)
	if err != nil || link.Scheme != "https" || !strings.EqualFold(link.Host, "github.com") || link.User != nil {
		return 0, fmt.Errorf("give a pull request number or GitHub PR URL: %w", ErrBadSource)
	}
	parts := strings.Split(strings.Trim(link.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "pull" {
		return 0, fmt.Errorf("give a GitHub pull request URL: %w", ErrBadSource)
	}
	if !githubOrigin(origin) || !strings.EqualFold(gitidentity.RepositoryPath(origin), parts[0]+"/"+parts[1]) {
		return 0, fmt.Errorf("the pull request URL does not belong to the selected repo: %w", ErrBadSource)
	}
	if number, err := strconv.Atoi(parts[3]); err == nil && number > 0 {
		return number, nil
	}
	return 0, fmt.Errorf("the pull request URL has no valid number: %w", ErrBadSource)
}

func githubOrigin(origin string) bool {
	if strings.HasPrefix(origin, "git@github.com:") {
		return true
	}
	remote, err := url.Parse(origin)
	return err == nil && strings.EqualFold(remote.Hostname(), "github.com")
}

func (source sourceTip) derive(line string) vcs.Start {
	base := cmp.Or(source.pr.BaseLine, source.LocalLine, source.RemoteRef)
	return vcs.Start{Kind: vcs.StartNew, Line: line, From: source.Commit, Base: base, NewOnly: true}
}

// OpenRequest asks for a new session on a branch or pull request.
type OpenRequest struct {
	Dir, Name string
	Source    api.CheckoutSource
	Agent     *AgentRequest
}

// OpenSource shares an existing checkout without switching or adopting it.
// open starts an ordinary session when the checkout isn't managed by muxsy.
func (m *Manager) OpenSource(ctx context.Context, request OpenRequest, open func(string) (Created, error)) (Created, error) {
	if err := m.requireMutations(); err != nil {
		return Created{}, err
	}
	if err := m.requireAgentLaunch(request.Agent); err != nil {
		return Created{}, err
	}
	repo, err := m.Repo(ctx, request.Dir)
	if err != nil {
		return Created{}, err
	}
	cfg, err := repo.config()
	if err != nil {
		return Created{}, err
	}
	unlock := m.lock(repo.Root)
	defer unlock()

	source, err := m.source(ctx, repo, request.Source)
	if err != nil {
		return Created{}, err
	}
	checkouts, err := m.deps.VCS.List(ctx, repo.Root)
	if err != nil {
		return Created{}, err
	}
	create := CreateRequest{SessionName: request.Name, Agent: request.Agent, forkPR: source.forkPR()}
	var match *vcs.OnDisk
	for _, checkout := range checkouts {
		if !source.candidate(checkout.Line) || !m.matches(ctx, repo, source, checkout) {
			continue
		}
		if match != nil {
			return Created{}, fmt.Errorf("both %s and %s match the source: %w", match.Path, checkout.Path, ErrBadSource)
		}
		match = &checkout
	}
	if match != nil {
		return m.openSourceCheckout(ctx, cfg, create, *match, open)
	}
	line, name, err := m.freeSourceCheckout(ctx, repo, cfg, source)
	if err != nil {
		return Created{}, err
	}
	create.Name = name
	if source.LocalLine != "" {
		create.Start = vcs.Start{Kind: vcs.StartExisting, Line: line}
	} else {
		create.Start = source.derive(line)
	}
	return m.create(ctx, repo, cfg, create)
}

func (source sourceTip) newLine() string {
	if source.pr.Number > 0 {
		return fmt.Sprintf("muxsy/pr-%d", source.pr.Number)
	}
	_, branch, _ := strings.Cut(strings.TrimPrefix(source.RemoteRef, "refs/remotes/"), "/")
	return branch
}

func (source sourceTip) candidate(line string) bool {
	if source.LocalLine != "" {
		return line == source.LocalLine
	}
	if source.fallbackLine(line) {
		return true
	}
	if source.pr.Number == 0 {
		return false
	}
	if source.pr.Fork {
		return line == source.pr.HeadOwner+"-"+source.pr.HeadLine
	}
	return line == source.pr.HeadLine
}

func (source sourceTip) fallbackLine(line string) bool {
	stem := source.newLine()
	if line == stem {
		return true
	}
	suffix, ok := strings.CutPrefix(line, stem+"-")
	n, err := strconv.Atoi(suffix)
	return ok && err == nil && n >= 2 && n <= forkNames && strconv.Itoa(n) == suffix
}

func (m *Manager) matches(ctx context.Context, repo Repo, source sourceTip, checkout vcs.OnDisk) bool {
	located, err := m.deps.VCS.Find(ctx, checkout.Path)
	if err != nil || resolved(located.Root) != resolved(repo.Root) || resolved(checkout.Path) != resolved(checkoutRoot(located)) {
		return false
	}
	line, err := m.deps.VCS.Line(ctx, checkout.Path)
	if err != nil || line != checkout.Line {
		return false
	}
	if line == source.LocalLine {
		return true
	}
	if source.pr.Number > 0 {
		state, found, err := m.deps.VCS.State(ctx, checkout.Path)
		if err != nil || !found {
			return false
		}
		if state.UpstreamRef != "" {
			if state.UpstreamRemote != source.pr.HeadRemoteURL || state.UpstreamRef != "refs/heads/"+source.pr.HeadLine {
				return false
			}
		} else if source.pr.Fork && !source.fallbackLine(line) {
			return false
		}
	}
	tip, err := m.deps.VCS.SourceTip(ctx, repo.Root, vcs.Source{Branch: "refs/heads/" + line})
	return err == nil && tip.Commit == source.Commit
}

func checkoutRoot(checkout vcs.Checkout) string {
	if checkout.Worktree != "" {
		return checkout.Worktree
	}
	return checkout.Root
}

func (m *Manager) freeSourceCheckout(ctx context.Context, repo Repo, cfg *repoconfig.Config, source sourceTip) (string, string, error) {
	line := source.LocalLine
	stem := source.newLine()
	if line != "" {
		stem = api.WorktreeName(line)
	}
	for n := 1; n <= forkNames; n++ {
		candidate := stem
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d", stem, n)
		}
		if source.LocalLine == "" {
			line = candidate
			if m.deps.VCS.HasLine(ctx, repo.Root, line) {
				continue
			}
		}
		name := api.WorktreeName(candidate)
		path := worktreePath(cfg.Worktree.Dir, repo.Root, name)
		if exists(path) {
			continue
		}
		_, found, err := m.deps.Worktrees.Get(ctx, path)
		if err != nil || !found {
			return line, name, err
		}
	}
	return "", "", fmt.Errorf("no free checkout name for %s: %w", stem, vcs.ErrLineExists)
}

func (m *Manager) openSourceCheckout(ctx context.Context, cfg *repoconfig.Config, request CreateRequest, checkout vcs.OnDisk, open func(string) (Created, error)) (Created, error) {
	path := resolved(checkout.Path)
	worktree, managed, err := m.deps.Worktrees.Get(ctx, path)
	if err != nil {
		return Created{}, err
	}
	if !managed {
		created, err := open(path)
		created.Entry, created.Reused = Entry{Path: path, Worktree: store.Worktree{Line: checkout.Line}}, true
		return created, err
	}
	if worktree.State != store.Ready && worktree.State != store.Kept {
		return Created{}, fmt.Errorf("the checkout at %s is %s; wait or finish setup before opening another session", path, worktree.State)
	}
	profile, err := cfg.Profile(worktree.Profile)
	if err != nil {
		return Created{}, err
	}
	request.Profile = worktree.Profile
	created, err := m.open(ctx, path, worktree, cfg, profile, request, "open")
	created.Reused = true
	return created, err
}
