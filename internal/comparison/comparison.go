// Package comparison resolves what to review on the checkout's host.
// Source control owns the versions and the contents of each diff.
package comparison

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/vcs"
)

// Source is the local review capability, independent of worktree management.
type Source interface {
	Root(context.Context, string) (string, error)
	Current(context.Context, string) (vcs.Baseline, error)
	Diff(context.Context, vcs.Range, vcs.DiffQuery) (vcs.Diff, error)
}

// Review binds reads to the checkout and version selected at open.
type Review struct {
	source     Source
	versions   vcs.Range
	published  forge.Published
	localTip   string
	checkLocal func(context.Context) error
}

func OpenWorktree(ctx context.Context, source Source, dir string) (Review, error) {
	base, err := source.Current(ctx, dir)
	if err != nil {
		return Review{}, err
	}
	return open(source, vcs.Range{Base: base, Live: true})
}

// OpenPinned takes versions resolved by the owning host, never client input.
func OpenPinned(source Source, base vcs.Baseline, after string) (Review, error) {
	return open(source, vcs.Range{Base: base, After: after})
}

func open(source Source, versions vcs.Range) (Review, error) {
	if versions.Base.Root == "" || versions.Base.Version == "" {
		return Review{}, errors.New("the checkout has no resolved comparison base")
	}
	if !versions.Live && versions.After == "" {
		return Review{}, errors.New("the comparison target is unavailable")
	}
	return Review{source: source, versions: versions}, nil
}

func (r Review) Root() string { return r.versions.Base.Root }

func (r Review) Versions() vcs.Range { return r.versions }

// Key identifies the endpoints across opens, not the changing live file bytes.
func (r Review) Key(host, selection string) string {
	v := r.versions
	parts := []string{host, selection, v.Base.Root, v.Base.Version, v.After}
	if p := r.published; p.ID != "" {
		parts = append(parts, p.Repository, p.ID, p.BaseLine, p.Base, p.HeadRepository, p.HeadLine, p.Head)
	}
	if r.localTip != "" {
		parts = append(parts, r.localTip)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (r Review) Validate(ctx context.Context) error {
	if r.checkLocal != nil {
		return r.checkLocal(ctx)
	}
	return nil
}

func (r Review) Read(ctx context.Context, query vcs.DiffQuery) (vcs.Diff, error) {
	if err := r.Validate(ctx); err != nil {
		return vcs.Diff{}, err
	}
	return r.source.Diff(ctx, r.versions, query)
}

// Query applies the same search rules regardless of the source of the files.
func Query(path, contains string, fullContext bool) (vcs.DiffQuery, error) {
	query := vcs.DiffQuery{Path: path, FullContext: fullContext}
	if fullContext && (path == "" || contains != "") {
		return vcs.DiffQuery{}, errors.New("full context requires one exact changed path without content search")
	}
	if contains == "" {
		return query, nil
	}
	if len(contains) > 512 {
		return vcs.DiffQuery{}, errors.New("content search is limited to 512 bytes")
	}
	if !strings.ContainsFunc(contains, unicode.IsUpper) {
		contains = "(?i)" + contains
	}
	pattern, err := regexp.Compile(contains)
	if err != nil {
		return vcs.DiffQuery{}, errors.New("invalid content search regular expression")
	}
	query.Contains = pattern
	return query, nil
}
