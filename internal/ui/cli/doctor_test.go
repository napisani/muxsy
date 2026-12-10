package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func TestADaemonOnAnotherBuildFailsHereAndWarnsOnAPeer(t *testing.T) {
	for _, test := range []struct {
		version string
		local   bool
		want    api.Health
	}{
		{"b1", true, api.HealthOK},
		{"b0", true, api.HealthFail},
		{"b0", false, api.HealthWarn},
	} {
		check := sameBuild("b1", api.HostReport{Version: test.version}, test.local)
		if check.Status != test.want || (test.want == api.HealthOK) != (check.Fix == "") {
			t.Errorf("%+v: %+v", test, check)
		}
	}
}

func TestADaemonThatCannotBeReachedFailsTheDoctor(t *testing.T) {
	for err, fix := range map[error]string{
		&api.MismatchError{Client: api.Current, Daemon: api.Protocol{Major: 3, Minor: 5}}: restartDaemon,
		errors.New("no daemon"): "log",
	} {
		var out bytes.Buffer
		env := Env{Stdout: &out, Stderr: &out, Version: "b1", Connect: func(context.Context) (*apiclient.Client, error) { return nil, err }}
		if code := Run(env, "", []string{"doctor"}); code != 1 {
			t.Errorf("%v: exit %d", err, code)
		}
		if !strings.HasPrefix(out.String(), "this host\n  ✗ daemon: ") || !strings.Contains(out.String(), fix) || !strings.HasSuffix(out.String(), "1 failure, 0 warnings\n") {
			t.Errorf("%v:\n%s", err, out.String())
		}
	}
}

func TestAPeersReportIsPrintedAsPlainLinesWithItsFixesNamingIt(t *testing.T) {
	var out bytes.Buffer
	printDoctor(Env{Stdout: &out}, api.HostCheck{Hosts: []api.HostReport{
		{Host: "mbp", Version: "b1", Protocol: "3.6", Checks: []api.Check{{Area: api.AreaConfig, Status: api.HealthOK, Summary: "loaded"}}},
		{Host: "box", Version: "b1", Protocol: "3.6", Checks: []api.Check{
			{Area: api.AreaAgent, Subject: "pi", Status: api.HealthFail, Summary: "no extension\x1b]0;owned\x07\nmbp (this host)", Fix: "muxsy agent adapter pi > x"},
			{Area: api.AreaWorktree, Status: "broken", Summary: "?"},
		}},
	}})
	want := "mbp (this host), build b1, protocol 3.6\n" +
		"  ✓ config: loaded\n\n" +
		"box, build b1, protocol 3.6\n" +
		"  ✗ agent pi: no extension]0;owned mbp (this host)\n" +
		"      fix, on box: muxsy agent adapter pi > x\n" +
		"  ✗ worktree: ?\n\n" +
		"2 failures, 0 warnings\n"
	if out.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", out.String(), want)
	}
}
