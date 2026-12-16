package comparison

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/internal/vcs"
)

var ErrBehind = errors.New("the local branch does not contain the published head. Choose Published PR or update the branch and refresh")

// PullRequest is one observation from the forge, not cached session metadata.
type PullRequest struct {
	Number                     int
	Repository, HeadRepository string
	BaseLine, HeadLine         string
	Base, Head                 string
}

type Forge interface {
	ResolvePullRequest(context.Context, vcs.State) (PullRequest, error)
}

// Ancestry is optional: a diff reader need not know about branches or history.
type Ancestry interface {
	Branch(context.Context, string) (vcs.State, error)
	CommonAncestor(ctx context.Context, root, first, second string) (string, error)
}

func (r Review) PullRequest() PullRequest { return r.pull }

func OpenPullRequest(ctx context.Context, source Source, forge Forge, dir string, local bool) (Review, error) {
	history, ok := source.(Ancestry)
	if !ok || forge == nil {
		return Review{}, errors.New("this host cannot resolve pull request comparisons")
	}
	root, err := source.Root(ctx, dir)
	if err != nil {
		return Review{}, err
	}
	branch, err := history.Branch(ctx, root)
	if err != nil {
		return Review{}, err
	}
	pr, err := forge.ResolvePullRequest(ctx, branch)
	if err != nil {
		return Review{}, err
	}
	if pr.Number < 1 || pr.Repository == "" || pr.HeadRepository == "" || pr.Base == "" || pr.Head == "" {
		return Review{}, errors.New("the forge did not identify both sides of the pull request")
	}
	tip := pr.Head
	if local {
		tip, err = localTip(ctx, source, history, root, pr.Head)
		if err != nil {
			return Review{}, err
		}
	}
	before, err := history.CommonAncestor(ctx, root, pr.Base, tip)
	if err != nil {
		return Review{}, err
	}
	base := vcs.Baseline{Root: root, Version: before}
	if !local {
		review, err := OpenPinned(source, base, pr.Head)
		if err != nil {
			return Review{}, err
		}
		review.pull = pr
		return review, nil
	}
	review, err := open(source, vcs.Range{Base: base, Live: true})
	if err != nil {
		return Review{}, err
	}
	review.pull = pr
	review.localTip = tip
	// A reset or branch switch can invalidate the promise that local includes the PR.
	review.checkLocal = func(ctx context.Context) error {
		current, err := history.Branch(ctx, root)
		if err != nil {
			return err
		}
		if current != branch {
			return errors.New("the checkout switched branches or upstreams. Refresh to review its current PR")
		}
		currentTip, err := source.Current(ctx, root)
		if err != nil {
			return err
		}
		if currentTip.Root != root || currentTip.Version != tip {
			return errors.New("the local revision changed. Refresh to verify that it includes the published head")
		}
		return nil
	}
	return review, nil
}

func localTip(ctx context.Context, source Source, history Ancestry, root, head string) (string, error) {
	current, err := source.Current(ctx, root)
	if err != nil {
		return "", err
	}
	ancestor, err := history.CommonAncestor(ctx, root, head, current.Version)
	if err != nil {
		return "", err
	}
	if ancestor != head {
		return "", ErrBehind
	}
	return current.Version, nil
}
