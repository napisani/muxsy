package forgetest

import (
	"context"
	"encoding/json"
	"os"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

// File is Elsewhere with the review of every line kept in a file, which a test
// of the real program writes. No file is no review.
type File string

func (File) Owns(remote string) bool { return (*Elsewhere)(nil).Owns(remote) }

func (f File) OfLine(ctx context.Context, line vcs.State) (forge.Review, error) {
	data, err := os.ReadFile(string(f))
	if os.IsNotExist(err) {
		return forge.Review{}, nil
	}
	var review forge.Review
	if err == nil {
		err = json.Unmarshal(data, &review)
	}
	if err != nil {
		return forge.Review{}, err
	}
	return (&Elsewhere{Review: review}).OfLine(ctx, line)
}
