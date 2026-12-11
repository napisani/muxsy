package repoconfig

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/luavm"
)

const loancrate = `
return {
  worktree = { base = "master" },
  files = { copy = { ".ignore", "apps/temporal-worker/.env.local" } },
  setup = { commands = { "scripts/setup-worktree.sh" } },
  teardown = { commands = { "scripts/worktree.sh destroy --force" } },
  profiles = {
    review = { setup = false, files = false, teardown = false, category = "Reviews" },
  },
  prepare_layout = function(ev)
    local review = ev.profile == "review"
    return {
      panes = {
        { command = review and "nvim" or "nvim-trust && nvim", focus = true, setup = true,
          env = review and { NVIM_NO_PROJECT_CONFIG = "1" } or nil },
        { agent = true, split = "horizontal" },
      },
    }
  end,
}
`

func TestTheLoancrateFileDecodesWithItsLayout(t *testing.T) {
	parsed, err := Parse("/r/.muxsy.lua", loancrate)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Worktree.Base != "master" || parsed.Worktree.Dir != DefaultDir || parsed.Worktree.OnRemoveLine != Keep {
		t.Fatalf("worktree=%+v", parsed.Worktree)
	}
	review, err := parsed.Profile("review")
	if err != nil || review.Setup.Or(true) || review.Category != "Reviews" {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	if !parsed.Merge.RemoveAfter.Or(true) || parsed.Merge.Strategy != MergeCommit {
		t.Fatalf("merge=%+v", parsed.Merge)
	}
	answer, ok, err := parsed.Layout(hook.Table{"profile": "review"})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	decoded, err := hook.Decode(func(l layout.Layout) (layout.Layout, error) { return l, nil })(answer)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Panes) != 2 || decoded.Panes[0].Command != "nvim" || decoded.Panes[0].Env["NVIM_NO_PROJECT_CONFIG"] != "1" || !decoded.Panes[1].Agent.Wanted {
		t.Fatalf("layout=%+v", decoded)
	}
}

func TestMistakesAreNamedByTheirPath(t *testing.T) {
	for source, want := range map[string]string{
		`return { worktree = { base = 3 } }`:             ".worktree.base",
		`return { workdir = "x" }`:                       "",
		`return { files = { copy = { "../out" } } }`:     ".files",
		`return { worktree = { on_remove_line = "x" } }`: ".worktree.on_remove_line",
	} {
		_, err := Parse("", source)
		var decodeErr *hook.DecodeError
		if !errors.As(err, &decodeErr) || decodeErr.Path != want {
			t.Errorf("%s: err=%v, want one at %q", source, err, want)
		}
	}
	if _, err := Parse("", `return { files = { copy = { "../out" } } }`); !errors.Is(err, ErrOutsideRepo) {
		t.Errorf("a path out of the repo: %v", err)
	}
	if _, err := Parse("", `return 3`); !errors.Is(err, luavm.ErrNotATable) {
		t.Errorf("a number: %v", err)
	}
}

func TestTheFileCanReachNothingOutsideLua(t *testing.T) {
	for _, global := range []string{"os", "io", "on", "run_command", "require", "print", "load", "dofile"} {
		parsed, err := Parse("", "return { name = "+global+" == nil and 'absent' or 'present' }")
		if err != nil || parsed.Name != "absent" {
			t.Errorf("%s is reachable: %+v err=%v", global, parsed, err)
		}
	}
	if _, err := Parse("", "while true do end"); !errors.Is(err, luavm.ErrTimedOut) {
		t.Fatalf("an endless loop: err=%v", err)
	}
}

func TestLoadReadsOnlyATrustedFile(t *testing.T) {
	root := t.TempDir()
	if state := Load(root, nil); state.Kind != Absent {
		t.Fatalf("absent: %+v", state)
	}
	path := filepath.Join(root, FileName)
	content := []byte(`return { worktree = { base = "main" } }`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	trust := map[string]string{}
	trusted := func(path string) (string, bool) { hash, ok := trust[path]; return hash, ok }
	if state := Load(root, trusted); state.Kind != Untrusted || state.Config != nil || state.Hash != Hash(content) {
		t.Fatalf("untrusted: %+v", state)
	}
	trust[path] = Hash(content)
	if state := Load(root, trusted); state.Kind != Trusted || state.Config.Worktree.Base != "main" {
		t.Fatalf("trusted: %+v", state)
	}
	// One byte more is a different file.
	if err := os.WriteFile(path, append(content, ' '), 0o644); err != nil {
		t.Fatal(err)
	}
	if state := Load(root, trusted); state.Kind != Untrusted {
		t.Fatalf("changed: %+v", state)
	}
	if err := os.WriteFile(path, []byte("return {"), 0o644); err != nil {
		t.Fatal(err)
	}
	trust[path] = Hash([]byte("return {"))
	if state := Load(root, trusted); state.Kind != Invalid || state.Problem == "" {
		t.Fatalf("invalid: %+v", state)
	}
}

func TestTrustDoesNotFollowACopyToAnotherRoot(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	content := []byte(`return { worktree = { base = "review" } }`)
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, FileName), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	trusted := func(path string) (string, bool) { return Hash(content), path == filepath.Join(first, FileName) }
	if one := Load(first, trusted); one.Kind != Trusted {
		t.Fatalf("approved checkout: %+v", one)
	}
	if copy := Load(second, trusted); copy.Kind != Untrusted || copy.Config != nil {
		t.Fatalf("copied config acquired trust: %+v", copy)
	}
}

func TestLayoutMistakesAreNamed(t *testing.T) {
	decode := hook.Decode(func(l layout.Layout) (layout.Layout, error) { return l, nil })
	for source, want := range map[string]error{
		`return { panes = {{}}, windows = {{ panes = {{}} }} }`:                      layout.ErrPanesOrWindows,
		`return { panes = {{}, {}} }`:                                                layout.ErrSplitRequired,
		`return { panes = {{}, { split = "vertical", target = 3 }} }`:                layout.ErrTarget,
		`return { panes = {{ focus = true }, { split = "vertical", zoom = true }} }`: layout.ErrTwoFocused,
		`return { panes = {{ agent = true, command = "x" }} }`:                       layout.ErrAgentAndCommand,
		`return { panes = {{ dir = "../x" }} }`:                                      layout.ErrOutsideWorktree,
	} {
		script, err := luavm.Evaluate("t", source)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := script.Data()
		script.Close()
		if _, err := decode(data); !errors.Is(err, want) {
			t.Errorf("%s: err=%v, want %v", source, err, want)
		}
	}
}
