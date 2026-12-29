// Package forge is the seam between muxsy and where people review work: a
// Forge hosts repositories and the Reviews of their lines. The types here are
// what muxsy knows of one, in words any forge has; how a forge is asked, and
// what it calls things, stays in its own package. GitHub (package
// forge/github) is the only implementation.
//
// A forge does what it can: Forge itself is only finding a line's Review, and
// the rest are optional groups a caller asks for, as mux.Backend's are.
package forge

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/vcs"
)

// State is where a Review stands.
type State string

const (
	Draft  State = "draft"
	Open   State = "open"
	Merged State = "merged"
	Closed State = "closed"
)

// Verdict is what its reviewers say, all together.
type Verdict string

const (
	NoVerdict        Verdict = ""
	ReviewNeeded     Verdict = "needed"
	Approved         Verdict = "approved"
	ChangesRequested Verdict = "changes-requested"
)

// Checks is how the checks the forge runs on a Review stand, all together.
type Checks string

const (
	NoChecks      Checks = ""
	ChecksPending Checks = "pending"
	ChecksPassing Checks = "passing"
	ChecksFailing Checks = "failing"
)

// Review is where others read a line's work. The zero Review is none.
type Review struct {
	// ID names it to its forge, which alone reads it.
	ID string `json:"id,omitempty"`
	// Label is how its forge writes it, such as #42, and Noun what it calls
	// one, such as pull request.
	Label string `json:"label,omitempty"`
	Noun  string `json:"noun,omitempty"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
	State State  `json:"state,omitempty"`
	// Base is the line it joins.
	Base    string  `json:"base,omitempty"`
	Verdict Verdict `json:"verdict,omitempty"`
	Checks  Checks  `json:"checks,omitempty"`
	// Failing names the checks that failed.
	Failing []string `json:"failing,omitempty"`
	// Comments is how many of the reviewers' comments are still open; a forge
	// that cannot count them says none.
	Comments int    `json:"comments,omitempty"`
	Stack    *Stack `json:"stack,omitempty"`
	// Head is the version it publishes, which only the source control reads.
	Head string `json:"head,omitempty"`
}

// Stack is a Review's place in a chain of Reviews, each joining the one below.
type Stack struct {
	Position int `json:"position"`
	Total    int `json:"total"`
	// Root is the ID of the bottom Review, which every member shares.
	Root string `json:"root"`
	// Below and Above are its neighbors; Above is one of several when the
	// chain forks.
	Below Link `json:"below,omitzero"`
	Above Link `json:"above,omitzero"`
}

// Link is another Review, as far as going to it needs.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Found reports whether there is a Review.
func (r Review) Found() bool { return r.ID != "" }

// Name is the Review as a sentence names it, such as "pull request #42".
func (r Review) Name() string { return strings.TrimSpace(r.Noun + " " + r.Label) }

// Settled reports whether nothing more will happen to it.
func (r Review) Settled() bool { return r.State == Merged || r.State == Closed }

// Forge hosts repositories.
type Forge interface {
	// Owns reports whether the forge hosts the repository at remote, a URL as
	// its source control writes it. A forge is asked about no other.
	Owns(remote string) bool
	// OfLine is the Review of the line checked out, or the zero Review.
	OfLine(ctx context.Context, line vcs.State) (Review, error)
}

// Parser reads a Review a person names.
type Parser interface {
	// Parse is the ID of the Review text names, by its label or address, in
	// the repository at remote.
	Parse(text, remote string) (string, error)
}

// Heads says what to fetch to work on a Review.
type Heads interface {
	// Noun is what the forge calls a Review, to offer one to check out.
	Noun() string
	Head(ctx context.Context, remote, id string) (Head, error)
}

// Head is a Review's work, ready to check out.
type Head struct {
	vcs.Head
	// Name is the Review's, as Review.Name; Slug names a line made for it.
	Name, Slug string
}

// Comparer says which published versions a Review compares.
type Comparer interface {
	Published(ctx context.Context, line vcs.State) (Published, error)
}

// Published is one reading of a Review's two sides.
type Published struct {
	ID, Label, Noun            string
	Repository, HeadRepository string
	BaseLine, HeadLine         string
	// Base and Head are versions, which only the source control reads.
	Base, Head string
}

// ErrNone is a repository no known forge hosts.
var ErrNone = errors.New("muxsy knows no review host for this repository")

// ErrUnsupported is a forge that cannot do what was asked.
var ErrUnsupported = errors.New("this repository's review host cannot do that")

// Set is the forges muxsy knows, which only the composition root lists.
type Set []Forge

// For is the forge that hosts remote.
func (s Set) For(remote string) (Forge, bool) {
	for _, known := range s {
		if remote != "" && known.Owns(remote) {
			return known, true
		}
	}
	return nil, false
}

// HeadNoun is what a Review of the repository at remote is called when Head can
// check one out, and empty when it cannot.
func (s Set) HeadNoun(remote string) string {
	heads, err := group[Heads](s, remote)
	if err != nil {
		return ""
	}
	if _, err := group[Parser](s, remote); err != nil {
		return ""
	}
	return heads.Noun()
}

// OfLine is line's Review from whichever forge hosts it, or the zero Review.
func (s Set) OfLine(ctx context.Context, line vcs.State) (Review, error) {
	known, ok := s.For(line.RemoteURL)
	if !ok {
		return Review{}, nil
	}
	return known.OfLine(ctx, line)
}

// group is remote's forge as an optional group T.
func group[T any](s Set, remote string) (T, error) {
	var none T
	known, ok := s.For(remote)
	if !ok {
		return none, ErrNone
	}
	found, ok := known.(T)
	if !ok {
		return none, ErrUnsupported
	}
	return found, nil
}

// Head is the work of the Review text names in the repository at remote.
func (s Set) Head(ctx context.Context, remote, text string) (Head, error) {
	parser, err := group[Parser](s, remote)
	if err != nil {
		return Head{}, err
	}
	id, err := parser.Parse(text, remote)
	if err != nil {
		return Head{}, err
	}
	heads, err := group[Heads](s, remote)
	if err != nil {
		return Head{}, err
	}
	head, err := heads.Head(ctx, remote, id)
	if err != nil {
		return Head{}, fmt.Errorf("%s: %w", text, err)
	}
	return head, nil
}

// Published is what the Review of line compares.
func (s Set) Published(ctx context.Context, line vcs.State) (Published, error) {
	comparer, err := group[Comparer](s, line.RemoteURL)
	if err != nil {
		return Published{}, err
	}
	return comparer.Published(ctx, line)
}
