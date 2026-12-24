package pullrequest

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/github"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
)

func TestEnrichOrdinaryGitTrackingWithoutLauncherMetadata(t *testing.T) {
	for _, test := range []struct {
		name, remote, ref, wantBranch string
		wantNumber                    int
	}{
		{name: "local", wantBranch: "arbitrary-local-name"},
		{
			name:       "renamed",
			remote:     "origin",
			ref:        "refs/heads/actual-head",
			wantBranch: "actual-head",
		},
		{
			name:       "fork",
			remote:     "fork",
			ref:        "refs/heads/reused",
			wantBranch: "contributor:reused",
		},
		{
			name:       "pull-ref",
			remote:     "origin",
			ref:        "refs/pull/42/head",
			wantNumber: 42,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				output, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, output)
				}
				return strings.TrimSpace(string(output))
			}
			git("init", "-b", "arbitrary-local-name")
			git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture")
			git("remote", "add", "origin", "https://github.com/owner/project.git")
			git("remote", "add", "fork", "git@github.com:contributor/project.git")
			if test.ref != "" {
				git("config", "branch.arbitrary-local-name.remote", test.remote)
				git("config", "branch.arbitrary-local-name.merge", test.ref)
			}
			finder := &fakeFinder{pullRequest: github.PullRequest{Found: true, Number: 42}}
			backend := muxtest.New(muxtest.Session("$1", "one"))
			backend.Paths = map[mux.SessionID][]string{"$1": {dir}}
			sessionHost := &gitHost{
				CommandHost: host.NewCommandHost("supermicro", command.Local{}, func(command.Runner) mux.Backend { return backend }),
				values:      map[metadata.Key]string{metadata.Key("category"): "Custom"},
			}
			session := snapshot.Session{Host: "supermicro", ID: "$1"}
			input := enrich.Input{Session: session, Host: sessionHost, Once: enrich.NewOnce()}
			pr, err := New(finder).Enrich(input)
			if err != nil || !pullRequestOf(pr).Found || finder.branch != test.wantBranch || finder.number != test.wantNumber {
				t.Fatalf("pr=%+v finder=%+v err=%v", pr, finder, err)
			}
			category, cached := sessionHost.values[metadata.Key("category")], sessionHost.values[metadata.PRKey]
			if category != "Custom" || cached == "" {
				t.Fatalf("category=%q cached PR=%q", category, cached)
			}
		})
	}
}

// gitHost reads Git through a CommandHost and keeps settings in memory, as
// the daemon's store does.
type gitHost struct {
	*host.CommandHost
	values map[metadata.Key]string
}

func (h *gitHost) SessionValue(_ string, key metadata.Key) (string, error) { return h.values[key], nil }

func (h *gitHost) SetSessionValue(_ string, key metadata.Key, value string) error {
	h.values[key] = value
	return nil
}
