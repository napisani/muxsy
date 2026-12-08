package config

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/snapshot"
)

func documentedHooks(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```lua\n(on\\(\"session\\..*?)```").FindAllSubmatch(raw, -1)
	if len(blocks) != 2 {
		t.Fatalf("configuration reference has %d session hook examples, want 2", len(blocks))
	}
	var source strings.Builder
	for _, block := range blocks {
		source.Write(block[1])
	}
	return source.String()
}

func TestTheDocumentedRemovalHookCancelsWhenTheWorktreeIsNotClean(t *testing.T) {
	const status = "git -C /work/tree status --porcelain"
	event := lifecycle.Subject{Host: host.Local, ID: "$2", Name: "work-feature", PanePaths: []string{"/work/tree"}}
	cases := []struct {
		name   string
		reply  reply
		cancel string
	}{
		{"clean", reply{out: ""}, ""},
		{"uncommitted changes", reply{out: " M file.go\n"}, "uncommitted changes in /work/tree"},
		{"git exits non-zero", reply{err: &command.ExitError{Code: 128, Stderr: "not a git repository", Err: errors.New("exit status 128")}}, "could not check /work/tree"},
		{"command cannot run", reply{err: command.ErrUnreachable}, "could not check /work/tree"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture()
			f.runner.replies[status] = c.reply
			engine := f.mustLoad(t, documentedHooks(t))
			result := fire(engine, lifecycle.SessionRemoving, event)
			if result.Veto != c.cancel {
				t.Fatalf("cancel = %q, want %q (warnings %v)", result.Veto, c.cancel, result.Warnings)
			}
		})
	}
}

func TestTheDocumentedCreationHookRequiresATicketID(t *testing.T) {
	engine := newFixture().mustLoad(t, documentedHooks(t))
	for name, wantCancel := range map[string]bool{"ENG-42-fix-login": false, "ENG-7": false, "scratch": true, "eng-42": true, "42-ENG": true} {
		result := fire(engine, lifecycle.SessionCreating, lifecycle.Subject{Host: host.Local, Name: name})
		if got := result.Veto != ""; got != wantCancel || len(result.Warnings) != 0 {
			t.Errorf("name %q: cancelled=%v (%q) warnings=%v, want cancelled=%v", name, got, result.Veto, result.Warnings, wantCancel)
		}
	}
}

func TestTheDocumentedHooksLoadAndRegister(t *testing.T) {
	engine := newFixture().mustLoad(t, documentedHooks(t))
	if len(engine.specs) != 3 {
		t.Fatalf("configuration examples register %d session hooks, want 3", len(engine.specs))
	}
}

func TestTheDocumentedListingHookHidesScratchSessions(t *testing.T) {
	engine := newFixture().mustLoad(t, documentedHooks(t))
	if shown, _ := listed(engine, snapshot.Session{Name: "scratch-x"}, snapshot.Session{Name: "main"}); shown[0] || !shown[1] {
		t.Fatalf("shown=%v", shown)
	}
}
