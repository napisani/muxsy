package vcs_test

import (
	"testing"

	"github.com/napisani/muxsy/internal/vcs"
)

func TestARepositoryIsNamedByTheEndOfItsAddress(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/loancrate/loancrate.git": "loancrate",
		"ssh://git@github.com/napisani/muxsy.git":    "muxsy",
		"git@github.com:owner/repository.git":        "repository",
		"https://gitlab.com/group/sub/app/":          "app",
		"/srv/git/team/app.git":                      "app",
		"https://example.com":                        "",
		"not-a-remote":                               "",
		"":                                           "",
	} {
		if got := vcs.RepoName(remote); got != want {
			t.Errorf("RepoName(%q)=%q want %q", remote, got, want)
		}
	}
}
