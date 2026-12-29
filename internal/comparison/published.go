package comparison

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

var ErrBehind = errors.New("the local branch does not contain the published head. Compare the published versions or update the branch and refresh")

// Publisher says what the review of a line has published.
type Publisher interface {
	Published(context.Context, vcs.State) (forge.Published, error)
}

// Ancestry is optional: a diff reader need not know about branches or history.
type Ancestry interface {
	Branch(context.Context, string) (vcs.State, error)
	CommonAncestor(ctx context.Context, root, first, second string) (string, error)
}

// Published is what the forge said of the two sides, zero for a comparison of
// uncommitted work.
func (r Review) Published() forge.Published { return r.published }

// OpenPublished compares what a line's review has published, or with local
// the checkout, to where the two sides parted.
func OpenPublished(ctx context.Context, source Source, publisher Publisher, dir string, local bool) (Review, error) {
	history, ok := source.(Ancestry)
	if !ok || publisher == nil {
		return Review{}, errors.New("this host cannot compare published work")
	}
	root, err := source.Root(ctx, dir)
	if err != nil {
		return Review{}, err
	}
	branch, err := history.Branch(ctx, root)
	if err != nil {
		return Review{}, err
	}
	published, err := publisher.Published(ctx, branch)
	if err != nil {
		return Review{}, err
	}
	if published.ID == "" || published.Repository == "" || published.HeadRepository == "" || published.Base == "" || published.Head == "" {
		return Review{}, errors.New("the review's host did not identify both of its sides")
	}
	tip := published.Head
	if local {
		tip, err = localTip(ctx, source, history, root, published.Head)
		if err != nil {
			return Review{}, err
		}
	}
	before, err := history.CommonAncestor(ctx, root, published.Base, tip)
	if err != nil {
		return Review{}, err
	}
	base := vcs.Baseline{Root: root, Version: before}
	if !local {
		review, err := OpenPinned(source, base, published.Head)
		if err != nil {
			return Review{}, err
		}
		review.published = published
		return review, nil
	}
	review, err := open(source, vcs.Range{Base: base, Live: true})
	if err != nil {
		return Review{}, err
	}
	review.published = published
	review.localTip = tip
	// A reset or branch switch can invalidate the promise that local includes what is published.
	review.checkLocal = func(ctx context.Context) error {
		current, err := history.Branch(ctx, root)
		if err != nil {
			return err
		}
		if current != branch {
			return errors.New("the checkout switched branches or upstreams. Refresh to compare its current review")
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
