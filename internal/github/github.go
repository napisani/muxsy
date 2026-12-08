// Package github defines the GitHub operations used by muxsy.
package github

type CheckStatus string

const (
	ChecksNone    CheckStatus = ""
	ChecksPending CheckStatus = "pending"
	ChecksPassing CheckStatus = "passing"
	ChecksFailing CheckStatus = "failing"
)

type ReviewStatus string

const (
	ReviewNone             ReviewStatus = ""
	ReviewRequired         ReviewStatus = "required"
	ReviewApproved         ReviewStatus = "approved"
	ReviewChangesRequested ReviewStatus = "changes-requested"
)

// PullRequest is the GitHub pull request associated with a Session's branch.
type PullRequest struct {
	Found         bool         `json:"found"`
	Number        int          `json:"number,omitempty"`
	Title         string       `json:"title,omitempty"`
	URL           string       `json:"url,omitempty"`
	State         string       `json:"state,omitempty"`
	Draft         bool         `json:"draft,omitempty"`
	Checks        CheckStatus  `json:"checks,omitempty"`
	Review        ReviewStatus `json:"review,omitempty"`
	StackPosition int          `json:"stack_position,omitempty"`
	StackTotal    int          `json:"stack_total,omitempty"`
	// StackRoot is the number of the stack's bottom pull request, shared by every member.
	StackRoot int `json:"stack_root,omitempty"`
}

type PullRequestFinder interface {
	FindPullRequest(repository, branch string) (PullRequest, error)
	FindPullRequestByNumber(repository string, number int) (PullRequest, error)
}
