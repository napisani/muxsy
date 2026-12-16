package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/vcs"
)

func (LocalReviews) Branch(ctx context.Context, root string) (vcs.State, error) {
	state, found, err := New(command.Local{}).State(ctx, root)
	if err != nil {
		return vcs.State{}, err
	}
	if !found || state.Line == "" {
		return vcs.State{}, errors.New("PR review needs a checked-out branch with an origin remote")
	}
	return state, nil
}

func (LocalReviews) CommonAncestor(ctx context.Context, root, first, second string) (string, error) {
	if !objectID.MatchString(first) || !objectID.MatchString(second) || len(first) != len(second) {
		return "", errors.New("expected full Git revision IDs for both sides")
	}
	var runner command.Local
	prefix := []string{"--no-replace-objects", "--no-lazy-fetch", "-C", root}
	if err := checkVersions(ctx, runner, prefix, first, second); err != nil {
		return "", err
	}
	// Without --all Git silently picks one ancestor for a criss-cross merge.
	out, err := runner.RunBounded(ctx, fileBytes, "git", append(prefix, "merge-base", "--all", first, second)...)
	if err != nil {
		return "", fmt.Errorf("cannot establish a common ancestor. Fetch the full history on the session host and refresh: %w", err)
	}
	base := strings.TrimSpace(string(out))
	if !objectID.MatchString(base) {
		return "", errors.New("the selected revisions have no unique common ancestor")
	}
	return base, nil
}
