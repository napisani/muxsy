package forge_test

import (
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/forge/forgetest"
	"github.com/napisani/muxsy/internal/forge/github"
	"github.com/napisani/muxsy/internal/vcs"
)

func TestEveryForgeKeepsTheContract(t *testing.T) {
	const onGitHub = "git@github.com:team/app.git"
	forgetest.Contract(t, github.New(command.Local{}), onGitHub, forgetest.Remote, "#12")
	forgetest.Contract(t, &forgetest.Elsewhere{}, forgetest.Remote, onGitHub, "!88")
}

// Two servers can each hold a team/app. Only the one a checkout came from is
// asked, and a server nobody knows is asked about by none.
func TestOnlyTheForgeThatHostsARepositoryIsAsked(t *testing.T) {
	elsewhere := &forgetest.Elsewhere{Review: forgetest.MergeRequest()}
	known := forge.Set{elsewhere}
	for remote, want := range map[string]bool{
		forgetest.Remote:                      true,
		"https://github.com/team/app.git":     false,
		"https://unknown.example/team/app":    false,
		"git@forge.example.evil:team/app.git": false,
	} {
		found, err := known.OfLine(t.Context(), vcs.State{RemoteURL: remote, Line: "fix"})
		if err != nil || found.Found() != want {
			t.Errorf("%s: %+v %v", remote, found, err)
		}
	}
	if len(elsewhere.Asked) != 1 {
		t.Fatalf("asked about %+v", elsewhere.Asked)
	}
}

func TestAForgeThatCannotDoSomethingSaysSo(t *testing.T) {
	known := forge.Set{&forgetest.Elsewhere{}}
	if _, err := known.Head(t.Context(), forgetest.Remote, "!88"); !errors.Is(err, forge.ErrUnsupported) {
		t.Errorf("checking out: %v", err)
	}
	if noun := known.HeadNoun(forgetest.Remote); noun != "" {
		t.Errorf("a %s is offered that cannot be checked out", noun)
	}
	if _, err := known.Published(t.Context(), vcs.State{RemoteURL: forgetest.Remote}); !errors.Is(err, forge.ErrUnsupported) {
		t.Errorf("comparing: %v", err)
	}
	if _, err := known.Head(t.Context(), "https://unknown.example/a/b", "1"); !errors.Is(err, forge.ErrNone) {
		t.Errorf("an unknown host: %v", err)
	}
}
