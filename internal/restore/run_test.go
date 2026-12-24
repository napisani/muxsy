package restore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/worktrees"
)

// splitting adds the splitter group to the in-memory backend.
type splitting struct{ *muxtest.Backend }

func (splitting) Shell(context.Context) (string, error) { return "/bin/sh", nil }
func (splitting) SplitPane(context.Context, mux.PaneID, mux.SplitSpec) (mux.PaneID, error) {
	return "%x", nil
}
func (splitting) SelectPane(context.Context, mux.PaneID, bool) error { return nil }

// noLauncher is a Launcher that is never used by a dry run.
type noLauncher struct{}

func (noLauncher) Start([]worktrees.AgentStart, worktrees.PaneMaker) ([]worktrees.Started, []string, error) {
	return nil, nil, errors.New("not for a dry run")
}

func pinned(t *testing.T, sessions ...SavedSession) *memory {
	t.Helper()
	file := open(t)
	if err := file.Save(ctx, Saved{BootID: "old", Sessions: sessions}); err != nil {
		t.Fatal(err)
	}
	if err := file.Pin(ctx); err != nil {
		t.Fatal(err)
	}
	return file
}

func session(name string, panes ...*SavedPane) SavedSession {
	node := PaneNode{Pane: panes[0]}
	for _, pane := range panes[1:] {
		first, next := node, PaneNode{Pane: pane}
		node = PaneNode{Horizontal: true, Percent: 50, First: &first, Second: &next}
	}
	return SavedSession{Name: name, Windows: []SavedWindow{{Name: "w", Active: true, Layout: node}}}
}

func dryRun(t *testing.T, file *memory, live []mux.Session, programs map[string]Program) (Report, error) {
	t.Helper()
	backend := muxtest.New(live...)
	backend.Supports.Split = true
	deps := Deps{
		Backend: splitting{backend}, Snapshots: file, Launcher: noLauncher{}, Agents: kinds.All(),
		Programs: func() map[string]Program { return programs },
	}
	return deps.Run(context.Background(), Options{DryRun: true})
}

func TestRestoreWithNothingPinnedSaysSo(t *testing.T) {
	file := open(t)
	if _, err := dryRun(t, file, nil, nil); !errors.Is(err, ErrNoSnapshot) {
		t.Fatalf("err=%v", err)
	}
}

func TestASessionWhoseNameIsLiveIsSkippedAndTheRestAreRestored(t *testing.T) {
	file := pinned(t, session("web", &SavedPane{Dir: "/src"}), session("api", &SavedPane{Dir: "/api"}))
	report, err := dryRun(t, file, []mux.Session{muxtest.Session("$1", "web")}, nil)
	if err != nil || !slices.Equal(report.Skipped, []string{"web"}) || !slices.Equal(report.Restored, []string{"api"}) {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestOnlyProgramsInTheListStartAgain(t *testing.T) {
	transcript := filepath.Join(t.TempDir(), "claude.jsonl")
	if err := os.WriteFile(transcript, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file := pinned(t, session("web",
		&SavedPane{Program: "node", Agent: &SavedAgent{Kind: "claude", Conversation: "7d1f", Transcript: transcript}},
		&SavedPane{Program: "node", Agent: &SavedAgent{Kind: "pi", Conversation: "abc"}},
		&SavedPane{Program: "nvim"},
		&SavedPane{Program: "htop"},
	))
	report, err := dryRun(t, file, nil, map[string]Program{"claude": {Resume: true}, "nvim": {Command: "nvim ."}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Started{{Session: "web", Program: "claude"}, {Session: "web", Program: "nvim"}}
	if !slices.Equal(report.Started, want) || len(report.Fallbacks) != 0 {
		t.Fatalf("started=%+v fallbacks=%+v", report.Started, report.Fallbacks)
	}
}

func TestAnAgentThatCannotBeResumedBecomesAShellWithAReason(t *testing.T) {
	file := pinned(t, session("web",
		&SavedPane{Agent: &SavedAgent{Kind: "claude"}},
		&SavedPane{Agent: &SavedAgent{Kind: "codex", Conversation: "0192", Transcript: "/gone/rollout.jsonl"}},
	))
	report, err := dryRun(t, file, nil, map[string]Program{"claude": {Resume: true}, "codex": {Resume: true}})
	if err != nil || len(report.Started) != 0 || len(report.Fallbacks) != 2 {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if report.Fallbacks[0].Program != "claude" || report.Fallbacks[1].Reason != "its session file is gone" {
		t.Fatalf("fallbacks=%+v", report.Fallbacks)
	}
}

func TestTwoPinnedPanesCannotResumeTheSameConversation(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "session")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	agent := SavedAgent{Kind: "pi", Conversation: "id", Transcript: f.Name()}
	file := pinned(t, session("first", &SavedPane{Agent: &agent}), session("second", &SavedPane{Agent: &agent}))
	report, err := dryRun(t, file, nil, map[string]Program{"pi": {Resume: true}})
	if err != nil || len(report.Started) != 1 || len(report.Fallbacks) != 1 || report.Fallbacks[0].Session != "second" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

type claimLauncher struct {
	vetoFirst bool
	calls     int
}

func (l *claimLauncher) Start(starts []worktrees.AgentStart, makePanes worktrees.PaneMaker) ([]worktrees.Started, []string, error) {
	l.calls++
	if l.vetoFirst && l.calls == 1 {
		return nil, nil, errors.New("veto before making panes")
	}
	panes, err := makePanes(make([]worktrees.Launch, len(starts)))
	if err != nil {
		return nil, nil, err
	}
	result := make([]worktrees.Started, len(panes))
	for i, pane := range panes {
		result[i] = worktrees.Started{Agent: "resumed", Pane: pane}
	}
	return result, nil, nil
}

func TestRestoreReleasesOnlyConversationsKnownNotToBeRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	agent := SavedPane{Agent: &SavedAgent{Kind: "pi", Conversation: "id", Transcript: path}}
	for _, tc := range []struct {
		name                                     string
		veto, failCreate, failBuild, failCleanup bool
		wantAttempts                             int
	}{
		{
			name:         "veto before any pane",
			veto:         true,
			wantAttempts: 2,
		},
		{
			name:         "session never created",
			failCreate:   true,
			wantAttempts: 2,
		},
		{
			name:         "half-made session removed",
			failBuild:    true,
			wantAttempts: 2,
		},
		{
			name:         "half-made session still live",
			failBuild:    true,
			failCleanup:  true,
			wantAttempts: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := muxtest.New()
			backend.Supports.Split = true
			backend.Errs = make(map[string]error)
			backend.NewIDs = []mux.SessionID{"$1", "$2"}
			first := session("first", &agent)
			if tc.failCreate {
				backend.Errs["create name=first"] = errors.New("creation refused")
			}
			if tc.failBuild {
				first.Windows = append(first.Windows, session("extra", &SavedPane{}).Windows[0])
				backend.Errs["spawn $1"] = errors.New("cannot add second window")
			}
			if tc.failCleanup {
				backend.Errs["kill $1"] = errors.New("still live")
			}
			launcher := claimLauncher{vetoFirst: tc.veto}
			deps := Deps{Backend: splitting{backend}, Snapshots: pinned(t, first, session("second", &agent)), Launcher: &launcher, Agents: kinds.All(), Programs: func() map[string]Program { return map[string]Program{"pi": {Resume: true}} }}
			report, err := deps.Run(t.Context(), Options{})
			if err != nil || launcher.calls != tc.wantAttempts || !slices.Contains(report.Restored, "second") {
				t.Fatalf("attempts=%d report=%+v err=%v", launcher.calls, report, err)
			}
			if tc.failCleanup {
				if len(report.Started) != 0 || len(report.Fallbacks) != 1 || report.Fallbacks[0].Session != "second" {
					t.Fatalf("duplicate not refused: %+v", report)
				}
			} else if len(report.Started) != 1 || report.Started[0].Session != "second" {
				t.Fatalf("later conversation not resumed: %+v", report)
			}
		})
	}
}

func TestADamagedSavedLayoutFailsItsSessionAlone(t *testing.T) {
	broken := SavedSession{Name: "broken", Windows: []SavedWindow{{Name: "w", Layout: PaneNode{Horizontal: true}}}}
	file := pinned(t, broken, session("web", &SavedPane{}))
	report, err := dryRun(t, file, nil, nil)
	if err != nil || len(report.Failed) != 1 || report.Failed[0].Session != "broken" || !slices.Equal(report.Restored, []string{"web"}) {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestAMultiplexerWithoutSplittingCannotRestore(t *testing.T) {
	file := pinned(t, session("web", &SavedPane{}))
	backend := muxtest.New()
	backend.Supports.Split = false
	deps := Deps{Backend: backend, Snapshots: file}
	var unsupported mux.ErrUnsupported
	if _, err := deps.Run(context.Background(), Options{DryRun: true}); !errors.As(err, &unsupported) {
		t.Fatalf("err=%v", err)
	}
}
