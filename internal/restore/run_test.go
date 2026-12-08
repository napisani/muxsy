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
	return deps.Run(context.Background(), true)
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
	if _, err := deps.Run(context.Background(), true); !errors.As(err, &unsupported) {
		t.Fatalf("err=%v", err)
	}
}
