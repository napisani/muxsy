package worktrees_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestAnUntrustedRepoFileStopsCreationUntilTrusted(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, "")
	write(t, filepath.Join(root, ".muxsy.lua"), `return { setup = { commands = { "touch ran" } } }`)
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "feat"); !strings.Contains(stderr, "not trusted") {
		t.Fatalf("stderr=%s", stderr)
	}
	if exists(root+"__worktrees/feat") || git(t, s, root, "branch", "--list", "feat") != "" {
		t.Fatal("an untrusted repo got a worktree")
	}
	if status := muxsy(t, s, "repo", "status", root); !strings.Contains(status, "untrusted") {
		t.Fatalf("status=%s", status)
	}
	muxsy(t, s, "repo", "trust", "--yes", root)
	if status := muxsy(t, s, "repo", "status", root); !strings.Contains(status, ": trusted") || !strings.Contains(status, "touch ran") {
		t.Fatalf("status=%s", status)
	}
	// One byte more, and it is untrusted again.
	write(t, filepath.Join(root, ".muxsy.lua"), `return { setup = { commands = { "touch ran" } } } `)
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "feat"); !strings.Contains(stderr, "not trusted") {
		t.Fatalf("stderr=%s", stderr)
	}
}

func TestANewWorktreeIsLaidOutCopiedAndOnANewLine(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`
prepare_layout = function(ev)
  return { panes = { { command = "sleep 600", setup = true }, { agent = true, split = "horizontal" } } }
end`)
	root := newRepo(t, s, `
return {
  files = { copy = { ".env" }, symlink = { "README", "missing" } },
  prepare_layout = function(ev)
    local panes = ev.default.panes
    panes[#panes + 1] = { command = "sleep 601", split = "vertical", target = 1, size = 30, dir = "sub", env = { WHERE = "here" }, focus = true }
    return { windows = { { name = "code", panes = panes }, { name = "logs", panes = { { command = "sleep 602" } } } } }
  end,
}`)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "sub", "keep"), "x\n")
	git(t, s, root, "add", "sub")
	git(t, s, root, "commit", "-q", "-m", "sub")

	created := create(t, s, root, "feat/one")
	path := root + "__worktrees/feat-one"
	if created.Worktree.Path != path || created.Worktree.Line != "feat/one" || created.Worktree.Base != "main" || created.Worktree.State != "ready" {
		t.Fatalf("created=%+v", created)
	}
	if line := git(t, s, path, "branch", "--show-current"); line != "feat/one" {
		t.Fatalf("line=%q", line)
	}
	if data, err := os.ReadFile(filepath.Join(path, ".env")); err != nil || string(data) != "SECRET=1\n" {
		t.Fatalf(".env=%q err=%v", data, err)
	}
	// README is tracked, so the checkout has it already: it is no link.
	if info, err := os.Lstat(filepath.Join(path, "README")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("README: %v %v", info, err)
	}
	// tmux numbers a window's panes by place: the one split below the first
	// comes before the one beside it.
	got := panes(t, s, created.Session)
	want := []string{"code 010 sleep 600", "code 110 sleep 601", "code 010 -l", "logs 100 sleep 602"}
	if len(got) != len(want) {
		t.Fatalf("panes:\n%s", strings.Join(got, "\n"))
	}
	for index := range want {
		fields := strings.SplitN(want[index], " ", 3)
		if !strings.HasPrefix(got[index], fields[0]+" "+fields[1]+" ") || !strings.Contains(got[index], fields[2]) {
			t.Fatalf("pane %d is %q, want %q", index, got[index], want[index])
		}
	}
	if !strings.Contains(got[1], "/feat-one/sub ") {
		t.Fatalf("the vertical pane is %s", got[1])
	}
	if sessions := s.Tmux("list-sessions", "-F", "#{session_name}"); !strings.Contains(sessions, "feat-one") {
		t.Fatalf("sessions=%s", sessions)
	}
}

func TestAnAgentGetsItsPromptOnlyOnceSetupSucceeds(t *testing.T) {
	s := sandbox.New(t)
	signal := filepath.Join(s.Root, "go")
	root := newRepo(t, s, `return { setup = { commands = { "echo setting up; while [ ! -f `+signal+` ]; do sleep 0.1; done; touch setup.log" } } }`)
	created := create(t, s, root, "feat", "--agent", "claude", "--prompt", "hello there")
	path := root + "__worktrees/feat"
	if created.Agent == "" || created.Send == "" || created.Worktree.State != "setting_up" {
		t.Fatalf("created=%+v", created)
	}
	// The built-in layout runs setup in the agent's pane, before the agent.
	s.Eventually(10*time.Second, func() (bool, string) {
		text := screen(s, created.Session)
		return strings.Contains(text, "setting up"), text
	})
	time.Sleep(time.Second)
	if status := muxsy(t, s, "agent", "send", "--json", created.Agent, "x"); status == "" {
		t.Fatal("no status")
	}
	if worktree, _ := worktree(t, s, path); worktree.State != "setting_up" {
		t.Fatalf("state=%s", worktree.State)
	}
	write(t, signal, "")
	inState(t, s, path, "ready")
	if !exists(filepath.Join(path, "setup.log")) {
		t.Fatal("setup did not run in the worktree")
	}
	if reply := muxsy(t, s, "agent", "wait", "--timeout", "30s", created.Send); !strings.Contains(reply, "reached") {
		t.Fatalf("wait=%s", reply)
	}
}

func TestAnAgentStartsOnceAFailedSetupIsFixed(t *testing.T) {
	s := sandbox.New(t)
	fixed := filepath.Join(s.Root, "fixed")
	root := newRepo(t, s, `return { setup = { commands = { "test -f `+fixed+`" } } }`)
	created := create(t, s, root, "feat", "--agent", "claude", "--prompt", "hello there")
	path := root + "__worktrees/feat"
	failed := inState(t, s, path, "setup_failed")
	if !strings.Contains(failed.Reason, "failed") {
		t.Fatalf("reason=%q", failed.Reason)
	}
	shows := func(want string) {
		t.Helper()
		s.Eventually(10*time.Second, func() (bool, string) {
			text := screen(s, created.Session)
			return strings.Contains(text, want), text
		})
	}
	shows("press Enter for a shell")
	s.Eventually(10*time.Second, func() (bool, string) {
		queue := muxsy(t, s, "agent", "queue", created.Agent)
		return strings.Contains(queue, "its worktree's setup failed"), queue
	})
	// Ctrl-C keeps the pane, and Enter opens a shell that returns to waiting.
	s.Tmux("send-keys", "-t", created.Session, "C-c", "Enter")
	s.Tmux("send-keys", "-t", created.Session, "echo in-a-$((40+2))-shell", "Enter")
	shows("in-a-42-shell")
	s.Tmux("send-keys", "-t", created.Session, "exit", "Enter")
	shows("press Enter for a shell")
	write(t, fixed, "")
	muxsy(t, s, "worktree", "setup", path)
	inState(t, s, path, "ready")
	if reply := muxsy(t, s, "agent", "wait", "--timeout", "30s", created.Send); !strings.Contains(reply, "reached") {
		t.Fatalf("the first prompt after the setup was fixed: %s", reply)
	}
}

func TestAWorktreeThatExistsIsOpenedOnlyWhenAsked(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	created := create(t, s, root, "feat")
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "feat"); !strings.Contains(stderr, "exists") {
		t.Fatalf("stderr=%s", stderr)
	}
	again := create(t, s, root, "feat", "--open-if-exists")
	if !again.Reused || again.Session != created.Session {
		t.Fatalf("again=%+v", again)
	}
	s.Tmux("kill-session", "-t", created.Session)
	reopened := create(t, s, root, "feat", "--open-if-exists")
	if !reopened.Reused || !sessionExists(s, reopened.Session) || len(reopened.Worktree.Sessions) != 1 {
		t.Fatalf("reopened=%+v", reopened)
	}
}

// A name a worktree of another line holds is refused rather than reopened,
// which would start work in the wrong checkout.
func TestANameOnAnotherLineIsRefusedNotReopened(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	created := create(t, s, root, "feat")
	_, err := s.Client().WorktreeCreate(context.Background(), api.WorktreeCreateParams{Dir: root, CreateWorktree: api.CreateWorktree{
		Name: "feat", Start: api.Start{New: &api.StartNew{Line: "other"}}, OpenIfExists: true,
	}})
	var refused *api.Error
	if !errors.As(err, &refused) || refused.Code != api.CodeExists || !strings.Contains(refused.Message, "is on feat, not other") {
		t.Fatalf("err=%v", err)
	}
	if git(t, s, root, "branch", "--list", "other") != "" {
		t.Fatal("the refused request made its line")
	}
	again := create(t, s, root, "feat", "--open-if-exists")
	if !again.Reused || again.Session != created.Session {
		t.Fatalf("the same line no longer reopens: %+v", again)
	}
}

func TestReopeningAManagedWorktreeChecksItsCurrentLine(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	tree := create(t, s, root, "feat")
	git(t, s, tree.Worktree.Path, "switch", "-c", "scratch")
	_, err := s.Client().WorktreeCreate(t.Context(), api.WorktreeCreateParams{Dir: root, CreateWorktree: api.CreateWorktree{
		Name: "feat", Start: api.Start{New: &api.StartNew{Line: "feat"}}, OpenIfExists: true,
	}})
	if !errors.Is(err, api.ErrExists) || git(t, s, tree.Worktree.Path, "branch", "--show-current") != "scratch" {
		t.Fatalf("reopen while on scratch: %v", err)
	}
}

func TestAnUnrecordedWorktreeOnAnotherLineIsNotAdopted(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return {}`)
	path := root + "__worktrees/feat-one"
	git(t, s, root, "worktree", "add", "-b", "feat-one", path)

	_, err := s.Client().WorktreeCreate(t.Context(), api.WorktreeCreateParams{
		Dir: root,
		CreateWorktree: api.CreateWorktree{
			Start: api.Start{New: &api.StartNew{Line: "feat/one"}}, OpenIfExists: true,
		},
	})
	if !errors.Is(err, api.ErrExists) {
		t.Fatalf("expected a worktree name collision, got %v", err)
	}
	if _, ok := worktree(t, s, path); ok {
		t.Fatal("the refused worktree was recorded")
	}
	reopened := create(t, s, root, "feat-one", "--open-if-exists")
	if !reopened.Reused || reopened.Worktree.Line != "feat-one" || !sessionExists(s, reopened.Session) {
		t.Fatalf("reopened=%+v", reopened)
	}
}

func TestAFailedCopyRollsTheWorktreeBack(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { files = { copy = { ".env" } } }`)
	if err := os.Chmod(filepath.Join(root, ".env"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, ".env"), 0o644) })
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "feat"); !strings.Contains(stderr, "copy files") {
		t.Fatalf("stderr=%s", stderr)
	}
	if exists(root+"__worktrees/feat") || git(t, s, root, "branch", "--list", "feat") != "" {
		t.Fatal("the failed worktree or its line stayed")
	}
	if _, ok := worktree(t, s, root+"__worktrees/feat"); ok {
		t.Fatal("its record stayed")
	}
}

func TestAHookCanVetoOrSupplyTheWorktree(t *testing.T) {
	s := sandbox.New(t)
	supplied := filepath.Join(s.Root, "elsewhere")
	if err := os.MkdirAll(supplied, 0o755); err != nil {
		t.Fatal(err)
	}
	s.WriteConfig(`
on("worktree.creating", function(ev)
  if ev.name == "no" then return false, "not that one" end
  if ev.name == "mine" then return "` + supplied + `" end
end)`)
	root := newRepo(t, s, `return { setup = { commands = { "touch ran" } } }`)
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "no"); !strings.Contains(stderr, "not that one") {
		t.Fatalf("stderr=%s", stderr)
	}
	created := create(t, s, root, "mine")
	if created.Worktree.Path != supplied || created.Worktree.Origin != "supplied" || created.Worktree.State != "ready" {
		t.Fatalf("created=%+v", created)
	}
	if stderr := fails(t, s, "worktree", "remove", "mine"); !strings.Contains(stderr, "supplied") {
		t.Fatalf("stderr=%s", stderr)
	}
	if exists(filepath.Join(supplied, "ran")) {
		t.Fatal("a supplied worktree was set up")
	}
}

func TestAReviewProfileSkipsSetupAndFilesAndFilesTheSession(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`categories = { "Reviews" }`)
	root := newRepo(t, s, `
return {
  files = { copy = { ".env" } },
  setup = { commands = { "touch ran" } },
  profiles = { review = { setup = false, files = false, category = "Reviews", env = { REVIEW = "1" } } },
  prepare_layout = function(ev)
    if ev.profile == "review" then return { panes = { { command = "echo review=$REVIEW; sleep 600" } } } end
  end,
}`)
	created := create(t, s, root, "pr-1", "--profile", "review")
	path := created.Worktree.Path
	if created.Worktree.State != "ready" || created.Worktree.Profile != "review" || exists(filepath.Join(path, ".env")) {
		t.Fatalf("created=%+v", created)
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		text := screen(s, created.Session)
		return strings.Contains(text, "review=1"), text
	})
	s.Eventually(10*time.Second, func() (bool, string) {
		list, err := s.Client().ListSessions(context.Background())
		if err != nil {
			return false, err.Error()
		}
		for _, session := range list.All {
			if session.Name == "pr-1" {
				return session.Category == "Reviews", "category " + session.Category
			}
		}
		return false, "no session pr-1"
	})
	if exists(filepath.Join(path, "ran")) {
		t.Fatal("setup ran for a review")
	}
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "x", "--profile", "nope"); !strings.Contains(stderr, `no profile "nope"`) {
		t.Fatalf("stderr=%s", stderr)
	}
}

func TestAnAgentSpawnedIntoANewWorktreeGetsItsAgentPane(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`
prepare_layout = { panes = { { command = "sleep 600" }, { agent = true, split = "horizontal", focus = true } } }`)
	root := newRepo(t, s, `return {}`)
	cmd := s.Command("muxsy", "agent", "spawn", "--json", "--dir", root, "--worktree", "feat", "codex", "hi")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v %s", err, output)
	}
	var started api.Spawned
	if err := json.Unmarshal(output, &started); err != nil || started.Worktree != root+"__worktrees/feat" || started.Send == "" {
		t.Fatalf("started=%s err=%v", output, err)
	}
	if reply := muxsy(t, s, "agent", "wait", "--timeout", "30s", started.Send); !strings.Contains(reply, "reached") {
		t.Fatalf("wait=%s", reply)
	}
	got := panes(t, s, started.Session)
	if len(got) != 2 || !strings.Contains(got[0], "sleep 600") || !strings.Contains(got[1], " 110 ") || !strings.Contains(got[1], "codex") {
		t.Fatalf("panes:\n%s", strings.Join(got, "\n"))
	}
}

func TestConcurrentCreatesInOneRepoBothSucceed(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { files = { copy = { ".env" } } }`)
	results := make(chan sandbox.Result, 2)
	for _, name := range []string{"one", "two"} {
		go func() {
			cmd := s.Command("muxsy", "worktree", "create", "--dir", root, name)
			output, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				code = 1
			}
			results <- sandbox.Result{Stdout: string(output), Code: code}
		}()
	}
	for range 2 {
		if result := <-results; result.Code != 0 {
			t.Fatalf("a create failed: %s", result.Stdout)
		}
	}
	for _, name := range []string{"one", "two"} {
		if !exists(filepath.Join(root+"__worktrees", name, ".env")) {
			t.Fatalf("%s is incomplete", name)
		}
	}
}

func TestAnAgentThatCannotStartUndoesTheWorktree(t *testing.T) {
	s := sandbox.New(t)
	s.WriteConfig(`on("spawn.creating", function(ev) return false, "no agents today" end)`)
	root := newRepo(t, s, `return {}`)
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "feat", "--agent", "claude"); !strings.Contains(stderr, "no agents today") {
		t.Fatalf("stderr=%s", stderr)
	}
	if stderr := fails(t, s, "worktree", "create", "--dir", root, "other", "--agent", "vim"); !strings.Contains(stderr, "vim") {
		t.Fatalf("stderr=%s", stderr)
	}
	for _, name := range []string{"feat", "other"} {
		if exists(root+"__worktrees/"+name) || git(t, s, root, "branch", "--list", name) != "" {
			t.Fatalf("%s stayed", name)
		}
	}
	if sessionExists(s, "feat") || sessionExists(s, "other") {
		t.Fatal("a session was made")
	}
}

func TestALayoutCommandCanCallTheUsersShellFunctions(t *testing.T) {
	s := sandbox.New(t)
	marker := filepath.Join(s.Root, "greeted")
	// The sandbox's shell is sh, which reads $ENV when interactive, as bash
	// reads ~/.bashrc.
	startup := filepath.Join(s.Root, "shrc")
	write(t, startup, "greet() { touch "+marker+"; }\n")
	s.NewSession("main")
	s.Tmux("set-environment", "-g", "ENV", startup)
	root := newRepo(t, s, `return { prepare_layout = { panes = { { command = "greet" } } } }`)
	create(t, s, root, "feat")
	s.Eventually(10*time.Second, func() (bool, string) {
		return exists(marker), "greet did not run"
	})
}

func TestAnAgentAddedAfterAFailedSetupSaysSo(t *testing.T) {
	s := sandbox.New(t)
	root := newRepo(t, s, `return { setup = { commands = { "exit 3" } } }`)
	created := create(t, s, root, "feat")
	inState(t, s, created.Worktree.Path, "setup_failed")
	again := create(t, s, root, "feat", "--open-if-exists", "--agent", "claude")
	var agents []api.Agent
	if err := json.Unmarshal([]byte(muxsy(t, s, "agent", "list", "--json")), &agents); err != nil {
		t.Fatal(err)
	}
	pane := ""
	for _, agent := range agents {
		if agent.ID == again.Agent {
			pane = agent.Pane
		}
	}
	s.Eventually(10*time.Second, func() (bool, string) {
		text := screen(s, pane)
		return pane != "" && strings.Contains(text, "setup failed"), text
	})
}
