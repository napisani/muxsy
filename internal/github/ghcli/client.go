// Package ghcli runs the gh executable: it finds pull requests for the
// daemon and opens one in the browser for the picker.
package ghcli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/github"
	"github.com/napisani/muxsy/internal/vcs"
)

const commandTimeout = 5 * time.Second

// Client implements GitHub actions with the gh CLI. gh calls carry an explicit
// repository, so they always run on the local Host.
type Client struct{ runner command.Runner }

func New(runner command.Runner) *Client { return &Client{runner: runner} }

func (client *Client) gh(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	return client.runner.Run(ctx, "gh", args...)
}

func (client *Client) FindPullRequest(repository, branch string) (github.PullRequest, error) {
	owner := ""
	if before, after, ok := strings.Cut(branch, ":"); ok {
		owner, branch = before, after
	}
	output, err := client.gh(
		"pr", "list",
		"--repo", repository,
		"--head", branch,
		"--state", "all",
		"--limit", "100",
		"--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,baseRefName,headRepositoryOwner",
	)
	if err != nil {
		return github.PullRequest{}, fmt.Errorf("gh pr list: %w", err)
	}
	var payload []pullRequestPayload
	if err := json.Unmarshal(output, &payload); err != nil {
		return github.PullRequest{}, fmt.Errorf("decode gh pr list: %w", err)
	}
	candidates := []pullRequestPayload{}
	open := []pullRequestPayload{}
	for _, pr := range payload {
		if owner != "" && !strings.EqualFold(pr.HeadRepositoryOwner.Login, owner) {
			continue
		}
		candidates = append(candidates, pr)
		if strings.EqualFold(pr.State, "OPEN") {
			open = append(open, pr)
		}
	}
	if len(open) > 1 {
		return github.PullRequest{}, fmt.Errorf("multiple open PRs match this Git branch")
	}
	if len(open) == 1 {
		return client.enrichPullRequest(repository, open[0]), nil
	}
	if len(candidates) == 0 {
		return github.PullRequest{}, nil
	}
	return client.enrichPullRequest(repository, candidates[0]), nil
}

type pullRequestPayload struct {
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
	BaseRefName       string        `json:"baseRefName"`
}

func (client *Client) FindPullRequestByNumber(repository string, number int) (github.PullRequest, error) {
	output, err := client.gh("pr", "view", strconv.Itoa(number), "--repo", repository, "--json", "number,title,url,state,isDraft,reviewDecision,statusCheckRollup,headRefName,baseRefName")
	if err != nil {
		return github.PullRequest{}, fmt.Errorf("gh pr view: %w", err)
	}
	var pr pullRequestPayload
	if err := json.Unmarshal(output, &pr); err != nil {
		return github.PullRequest{}, fmt.Errorf("decode gh pr view: %w", err)
	}
	if pr.Number != number || number < 1 {
		return github.PullRequest{}, fmt.Errorf("gh pr view returned a different PR")
	}
	return client.enrichPullRequest(repository, pr), nil
}

func (client *Client) enrichPullRequest(repository string, pr pullRequestPayload) github.PullRequest {
	result := github.PullRequest{
		Found: true, Number: pr.Number, Title: pr.Title, URL: pr.URL,
		State: pr.State, Draft: pr.IsDraft, Checks: aggregateChecks(pr.StatusCheckRollup),
		Review: reviewStatus(pr.ReviewDecision),
	}
	if strings.EqualFold(pr.State, "OPEN") {
		result.StackPosition, result.StackTotal, result.StackRoot = client.findStackPosition(
			repository,
			pullRequestRelation{Number: pr.Number, Head: pr.HeadRefName, Base: pr.BaseRefName},
		)
	}
	return result
}

type pullRequestRelation struct {
	Number int    `json:"number"`
	Head   string `json:"headRefName"`
	Base   string `json:"baseRefName"`
}

func (client *Client) findStackPosition(repository string, selected pullRequestRelation) (position, total, root int) {
	output, err := client.gh(
		"pr", "list",
		"--repo", repository,
		"--state", "open",
		"--limit", "1000",
		"--json", "number,headRefName,baseRefName",
	)
	if err != nil {
		return 0, 0, 0
	}
	var relations []pullRequestRelation
	if json.Unmarshal(output, &relations) != nil {
		return 0, 0, 0
	}
	return stackPosition(selected, relations)
}

func stackPosition(selected pullRequestRelation, relations []pullRequestRelation) (position, total, root int) {
	if selected.Head == "" {
		return 0, 0, 0
	}
	byHead := make(map[string]pullRequestRelation, len(relations)+1)
	for _, relation := range relations {
		if relation.Head != "" {
			byHead[relation.Head] = relation
		}
	}
	byHead[selected.Head] = selected

	position = 1
	bottom := selected
	seen := map[string]bool{selected.Head: true}
	for {
		parent, found := byHead[bottom.Base]
		if !found || seen[parent.Head] {
			break
		}
		seen[parent.Head] = true
		bottom = parent
		position++
	}

	children := make(map[string][]pullRequestRelation)
	for _, relation := range byHead {
		children[relation.Base] = append(children[relation.Base], relation)
	}
	total = stackDepth(bottom, children, make(map[string]bool))
	if total < 2 {
		return 0, 0, 0
	}
	return position, total, bottom.Number
}

func stackDepth(root pullRequestRelation, children map[string][]pullRequestRelation, visiting map[string]bool) int {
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
	Conclusion string `json:"conclusion"`
	Status     string `json:"status"`
	State      string `json:"state"`
}

func aggregateChecks(checks []checkRollup) github.CheckStatus {
	if len(checks) == 0 {
		return github.ChecksNone
	}
	result := github.ChecksPassing
	for _, check := range checks {
		if checkFailed(check) {
			return github.ChecksFailing
		}
		if checkPending(check) {
			result = github.ChecksPending
		}
	}
	return result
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

func reviewStatus(decision string) github.ReviewStatus {
	switch strings.ToUpper(decision) {
	case "APPROVED":
		return github.ReviewApproved
	case "CHANGES_REQUESTED":
		return github.ReviewChangesRequested
	case "REVIEW_REQUIRED":
		return github.ReviewRequired
	default:
		return github.ReviewNone
	}
}

func (client *Client) OpenPullRequest(url string) error {
	if _, err := client.gh("pr", "view", url, "--web"); err != nil {
		return fmt.Errorf("gh pr view --web: %w", err)
	}
	return nil
}

var _ github.PullRequestFinder = (*Client)(nil)

// PullRequestCheckout is what checking out pull request number of
// repository needs. A fork's URL takes the scheme of origin's, remoteURL, so
// it authenticates as origin does.
func (client *Client) PullRequestCheckout(remoteURL, repository string, number int) (vcs.PullRequest, error) {
	output, err := client.gh("pr", "view", strconv.Itoa(number), "--repo", repository, "--json", "number,headRefName,baseRefName,headRepositoryOwner,headRepository,isCrossRepository")
	if err != nil {
		return vcs.PullRequest{}, fmt.Errorf("gh pr view: %w", err)
	}
	var pr struct {
		Number              int    `json:"number"`
		HeadRefName         string `json:"headRefName"`
		BaseRefName         string `json:"baseRefName"`
		IsCrossRepository   bool   `json:"isCrossRepository"`
		HeadRepositoryOwner struct {
			Login string `json:"login"`
		} `json:"headRepositoryOwner"`
		HeadRepository struct {
			Name string `json:"name"`
		} `json:"headRepository"`
	}
	if err := json.Unmarshal(output, &pr); err != nil {
		return vcs.PullRequest{}, fmt.Errorf("decode gh pr view: %w", err)
	}
	if pr.Number != number || pr.HeadRefName == "" {
		return vcs.PullRequest{}, fmt.Errorf("gh pr view returned no pull request %d", number)
	}
	checkout := vcs.PullRequest{Number: number, HeadLine: pr.HeadRefName, BaseLine: pr.BaseRefName, HeadRemoteURL: remoteURL}
	if pr.IsCrossRepository {
		checkout.Fork, checkout.HeadOwner = true, pr.HeadRepositoryOwner.Login
		path := pr.HeadRepositoryOwner.Login + "/" + pr.HeadRepository.Name + ".git"
		checkout.HeadRemoteURL = "https://github.com/" + path
		if strings.HasPrefix(remoteURL, "git@") {
			checkout.HeadRemoteURL = "git@github.com:" + path
		}
	}
	return checkout, nil
}
