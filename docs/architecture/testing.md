# Testing

This page explains how to choose a test and run the real-code harness.
Muxsy tests core rules at the boundary that decides them and user-visible
behavior on the surface that shows it. The end-to-end harness builds the
real `muxsy` binary and exercises it with tmux, ssh, Git and terminals.

Only two things are replaced:

- **Agent programs** (Claude Code, Codex, Devin, Pi), because running them costs
  inference. Fakes reproduce what muxsy observes of them.
- **Other hosts**, which run in a container instead of on another machine.
  The container is a real host: sshd, tmux, git, mosh and a Linux muxsy.
  The tests run the Docker build by image ID and give each container its own
  tmux server. The daemon and SSH commands select that socket explicitly.

For proposed checks and the behavior each would protect, see the [future test coverage backlog](../future-test-coverage.md).

## Plugin authoring checks

`internal/webui` builds the TSX recipes in the embedded plugin guide with
the production compiler. `e2e/web/plugins_test.go` checks both live and
fixture tabs, including layout reports at desktop and phone widths, and
exercises selection edits, completions and text attachments. `e2e/mcp`
reads an installed plugin's documentation through the real server. These
browser tests are development checks, not dependencies of preview mode.

## Choosing a test

1. **Name the promise and its observer.** State what would go wrong and who
   could tell. Prioritize lost files, a wrong recipient, duplicate side effects,
   stale ownership and false success. Resolve an ambiguous promise before
   turning current behavior into a test.
2. **Check existing evidence.** Look at the closest tests, [registered
   checks](../../verification/cases) and [client parity](../client-parity.md).
   Name a plausible fault they would miss. Extend the nearest check that can
   see it. If it already fails for that fault, cite it and stop unless a
   separate boundary still needs evidence.
3. **Choose by failure mode.** Use the cheapest real boundary that can
   distinguish correct from wrong. Add a second strategy only if it answers a
   different question.

| Risk | Check | Evidence that matters |
|---|---|---|
| Known example, regression or small finite policy matrix | Unit test or exhaustive table with `go test` or `bun test`. Use a temporary real database or Git checkout for storage semantics. | Observable result and side effects, including what remained untouched on refusal. |
| Many valid inputs obey one rule | Generate structured inputs with rapid in Go or fast-check with `bun test`. Construct legal collisions and edge cases. | Compare with an independent expectation, not a copy of the algorithm. Retain a minimized witness and replay information. Fixed examples need no generator. |
| Unexpected input shapes at a decoder or normalization boundary | Seed Go’s coverage-guided `testing.F` with realistic and boundary inputs. Use fast-check for generated web inputs; it does not supply coverage feedback. | Assert meaningful refusal, round trip, output bound or conservation rule, not only absence of a crash. Normal Go tests replay the seed corpus; active fuzzing is a separate run. |
| A sequence of valid actions can break a core invariant | Drive real code against a small reference model. Use bounded TLA+/TLC for high-consequence ordering, concurrency or restart risks. | Map each model step to an actual operation; name bounds and assumptions. A guard or replay checks code; a TLC pass covers the model. |
| Wiring, timing or native behavior may differ from the core | Use the existing sandbox and the real API, CLI, MCP, picker PTY or Playwright surface. For shared picker/web tasks, cover both per the parity checklist. | Observe target and outcome, including empty states. Control completion order or wait for events rather than sleeping. |
| A consequential assertion might accept a plausible wrong answer | Mutate one production decision in a disposable copy. Predict which assertion should fail. | Green baseline, intended assertion failure, green unmodified rerun. Compilation errors, flakes and timeouts are inconclusive; no repository-wide score target. |

For example, assert in a real scratch repo that refused worktree removal
preserves the checkout and ref. Model the ordering if a session could open
during removal. Another UI confirmation snapshot adds no evidence for either
promise. Conversely, a mobile Back action losing focus needs a browser test,
not a daemon model.

4. **Choose the formal workflow when applicable.** For a covered change,
   follow [muxsy-verify](../../.agents/skills/muxsy-verify/SKILL.md). For an
   uncovered invariant, use `/create-formal-verification-skill` to extend
   that runbook and register the check. If a merge or refactor bypassed it,
   use `/maintain-formal-verification-skill` to check drift from the recorded
   sync commit, including new writers and changes to Go/web observations.
   A surviving old model is not evidence its steps still match the code.
5. **Stop when the remaining risk is explicit.** Report the promise, the
   narrow command run and what it cannot establish. For a fix, demonstrate
   the failure before the fix where feasible. Keep deterministic regressions
   cheap; budget longer campaigns separately. Record unfinished coverage in
   the backlog instead of duplicating a passing test at another layer.

The [pilot batch](../future-test-coverage.md#first-pilot-batch) lists runnable
examples. Run `make test-mutations` from muxsy for the opt-in
[mutation suite](../../verification/README.md#mutation-tests).

## Web model checks

From the monorepo root, run `make test-tla FILTER=muxsy-web`. The
[web models](../../web/tla/) call the actual fuzzy file filter and diff
anchor builder. They cover case and repeated letters, selection direction,
side, and hunk boundaries in a small diff. The terminal model checks the
real parser's semicolon and colon RGB colors, style attributes, and reset.
The [event mirror model](../../web/tla/event-mirror.tla.ts) runs the actual
mirror and reconnect batch fold for two daemon generations and two hosts.
It checks sequence deduplication, host removal, snapshot replacement, and
replay gaps. [Route fragments](../../web/tla/route-fragment.tla.ts) retain empty
positional slots, and [diff reads](../../web/tla/diff-reads.tla.ts) check view and
context selection. Web unit tests exercise reconnect from the last good cursor,
settings writes with repeated values, forms, marks, and the shared Go fixture.
The bounded checks also exercise create requests, attention marks, session search,
annotation quoting, reconnect delays, and reply-slot correlation. Neither the
models nor the fake socket cover a real browser restart. [Send delivery](../../web/tla/send-delivery.tla.ts)
checks that a draft being sent cannot be sent again and that only a message
none of which was typed can be taken back. [Setting writes](../../web/tla/settings-writes.tla.ts)
checks latest-wins admission and independent keys; the fake socket tests also
hold a write in flight. The Go/TLC suite stays separate.

## The harness

The suite is its own Go module, `pub/muxsy/e2e`, on the same Go version as
muxsy (1.26, which tui-test's Go binding needs). tui-test bundles prebuilt
native engines (about 54 MB); a module of its own keeps them out of muxsy's
vendor directory and its Nix build. The module reaches muxsy through a
`replace` of `github.com/napisani/muxsy` to `..`, and uses its `api` and
`apiclient` packages as any client would.

Package `e2e/sandbox` gives every test its own world:

- **The real binary,** built from `cmd/muxsy` once per run by `make e2e`
  (`MUXSY_E2E_BUILT` names the directory), or once per test process without
  it. It is linked with `internal/pace`'s rate at 4, so the waits muxsy
  itself chooses, such as ten seconds of a still screen, pass four times as
  fast. A timeout that bounds a failure keeps its length.
- **Private directories:** home, XDG directories, state directory, config
  (`init.lua`), and a runtime directory under a short `/tmp` path, since a
  unix socket path is limited to about 100 bytes.
- **A private tmux server.** A `tmux` shim first on `PATH` adds
  `-L <socket> -f /dev/null` to every call, and `TMUX_TMPDIR` points into
  the sandbox. The daemon, spawn and attach all run `tmux` by name, so they
  all reach the test server. `TMUX` and `TMUX_PANE` are unset: `$TMUX`
  overrides `TMUX_TMPDIR`, and a test must never reach the user's server.
- **Cleanup that checks itself:** it stops the daemon and the tmux server,
  and fails the test when a process started in the sandbox outlives it.
- **Evidence on failure:** the daemon's log, what every tmux pane shows, and
  for terminal tests tui-test's trace and recording.

`make e2e` runs the suite in a Linux container (`e2e/Dockerfile`,
`e2e/run.sh`), which takes about 80 seconds on an 18-core Mac with Docker's
image and caches warm. The tests start some fifty thousand processes, and
macOS, above all with endpoint security, starts them some fifty times slower
than Linux: on the host the same suite takes over ten minutes and its slowness
shows as flakes. `make e2e ARGS='./picker -run TestQCloses -count=20'` runs a
part, or repeats one test to find how often it fails. `make e2e-native` runs
the suite on the host, for what only macOS does. The monorepo runs `make e2e`
as the `test-e2e` task (`make test-e2e FILTER=muxsy`). It is not part of
`make check`.

## One driver per surface

| Surface | Driver | Asserts on |
| --- | --- | --- |
| Daemon | `apiclient` against the real daemon process | method results, the event stream, the database, tmux |
| CLI | [testscript](https://pkg.go.dev/github.com/rogpeppe/go-internal/testscript) scripts (`.txtar`) running `muxsy` | stdout, stderr, exit codes |
| MCP | the MCP go-sdk client over `CommandTransport`, running `muxsy agent mcp` | the tool list (golden file), each tool's results |
| Picker and other terminal UIs | [tui-test](https://github.com/microsoft/tui-test)'s Go binding running a real tmux client; the picker opens as a popup through a real key binding | the screen, through waiting text locators and snapshots, and the daemon's state through the API |
| Web page | [Playwright](https://playwright.dev)'s Chromium through playwright-go, a fresh browser context per test, paired with the sandbox's daemon through the link `muxsy web` prints | the page, through role, label and text locators that wait, its address, and tmux and the daemon's state |

Terminal tests run a 200×50 terminal, a laptop's, in which the picker's
popup opens at half size as dotfiles binds it. They wait for screen states
and never sleep: typing only queues input, and a closing picker clears its
screen before its popup goes, so a test waits for the process to exit
before pressing the next key. They pin the terminal size and `TERM`, send named keys for controls,
and normalize volatile cells (times, ids) before comparing snapshots. A tmux
`display-popup` started from a command does not return until the popup
closes, so the harness runs it in the background, or presses the bound key.

The web page's tests run in a 1280×800 window, or a 390×844 phone with touch.
The daemon serves the page built into it, so `make e2e` builds the page first,
and `browser.Main` refuses to run without it. Playwright's Chromium (the
headless shell) installs on first use; a test's config starts with
`browser.Listen` so its daemon serves the page on loopback. The picker's
switching, closing, help and quick-jump tags have no counterpart on the page,
so those tests have none.

On NixOS with nix-ld enabled, Playwright's downloaded shell may still fail
to load `libglib-2.0.so.0` or other libraries. From `pub/muxsy`, supply them
for the test process only (Bash, with `<nixpkgs>` on the Nix search path):

```bash
make web
libs=$(nix-build --no-out-link -E '
  with import <nixpkgs> {};
  writeText "playwright-libs" (lib.makeLibraryPath [
    glib nspr nss at-spi2-core dbus libx11 libxcomposite libxdamage
    libxext libxfixes libxrandr libgbm expat libxcb libxkbcommon
    systemd alsa-lib
  ])')
(cd e2e && LD_LIBRARY_PATH=$(<"$libs") go test -count=1 ./web)
```

The picker and web suites also run the [example clients](../../examples/).
Both leave the client open through a daemon restart and check that it drops
old rows, loads the new `ui_config` title, and keeps receiving session changes.
The web test runs the `make web-example` build at a custom mount with the
original pairing. The board uses the same browser client module as the embedded
page. The terminal example also previews and switches in the sandbox's tmux
server.

## Packages

| Package | Covers |
| --- | --- |
| `e2e/daemon` | the API: list, set, remove, events, `ui.get`/`ui.set` |
| `e2e/cli` | the command line, as testscript scripts in `cli/testdata` |
| `e2e/picker` | the picker in a real terminal |
| `e2e/web` | the web page in a real browser: what the picker's tests cover where the page does it too (filtering, categories, sort, removal, creating, agents' states and views, replies, answering, the inbox, automations), and the page's own: pairing and revoking, the live terminal, marks and forking |
| `e2e/mcp` | the MCP server and its golden tool list |
| `e2e/orchestrate` | spawning, messaging and waiting on agents, once per fake |
| `e2e/worktrees` | making, setting up, merging and removing worktrees in real git repos, with a fake `gh` for pull requests |
| `e2e/restore` | a layout saved, pinned and restored across a real tmux server's restart, with allowlisted programs and agents resumed |
| `e2e/automations` | runtime programs and event triggers prompting real fakes, and the loop guard |
| `e2e/agents` | the fakes' screens and hooks against the recorded real programs |
| `e2e/hosts` | other hosts over ssh and mosh, in containers |
| `e2e/multiplexers` | the daemon, CLI and fake agents once per multiplexer: listing, removing, previewing, spawning, messaging and answering agents |
| `e2e/conformance` | the fakes' scenarios against the real programs, on request |
| `e2e/screenshots` | the README's screenshots, made on request (`MUXSY_SCREENSHOTS=<dir>`); nothing otherwise |
| `e2e/sandbox`, `e2e/tui`, `e2e/browser`, `e2e/remote` | the harness: sandboxes, terminals, browsers, containers |

## Fake agents

Each agent program has a package of its own under `e2e/agents`, as in
muxsy's `internal/agents`, each implementing `agents.Agent` and registered in `e2e/agents/fakes`, as muxsy's
programs implement `agents.Program` and are registered in `kinds`. A test
holds the registry to the programs muxsy can start, so a new agent cannot
ship without one.

`agents.Agent` is everything a test may know of one program: its fake, where
it loads muxsy's adapter, the MCP server its arguments register, whether it
reports a failed turn, and the recorded states its fake must match. What
only some programs do is an optional interface, as in muxsy: `Approver` (asks
approval, and the command that makes the real one ask), `Truster` (asks to
trust a new directory) and `Recorder` (keeps session records in the user's
home). Tests ask these; none names a program to decide what to expect.

The sandbox builds one binary, `agents/fake`, and links it under each
program's command name, first on `PATH`, shadowing the user's own; it runs
the fake its name says. It installs the adapters where each `AdapterPath`
says, as dotfiles does.

Package `agents` is also what the fakes share: the terminal, keys and
bracketed paste, and turns. Each fake reproduces only what muxsy observes:

1. **The screen:** idle, draft, working, approval and question dialogs, the
   done line ending a turn, as the real program draws them.
2. **Reports:** the Claude Code and Codex fakes run the hooks their settings
   configure, with the payloads the real programs pass. The Pi fake runs the
   installed extension itself, in Node, as Pi does.
3. **Session files** in each program's format, from which muxsy reads an
   agent's conversation, and its last reply after a restart. The OpenCode fake
   answers `opencode api` instead.
4. **Arguments:** each writes the arguments it ran with to
   `$MUXSY_E2E_AGENTS`, such as Claude's `--mcp-config`.

A prompt tells a fake how to answer: `[slow 3s]` works three seconds,
`[ask]` asks approval first (Enter approves, Escape denies), `[question]`
asks a question, `[fail]` ends the turn with an error; anything else gets
`ok: ` and the prompt's first line.

### Recordings, and keeping the fakes honest

The real programs' screens and hook payloads are recorded in
`internal/agents/<agent>/testdata`, beside the code that reads them, with
the version recorded: Claude Code 2.1.308 (with vim mode on), Codex 0.164.0,
Pi 1.4.0 and Devin 3000.18.2, whose cloud mode's screens are under
`devin/testdata/cloud`. OpenCode 2.5.0 was recorded against a loopback mock
provider. For Antigravity 1.5.29, only the sign-in screen was recorded;
its post-sign-in screens and hook examples are synthetic. muxsy's own unit tests read them, and
`e2e/agents/fidelity_test.go` drives each fake into the same states and
checks that muxsy's parsers read the fake's screen as they read the
recording. Every hook a fake runs is kept in `$MUXSY_E2E_AGENTS`, and the
same test checks muxsy reads each one as it reads that hook in the
recorded `hooks.jsonl`.

`e2e/conformance` runs the fakes' scenarios against the real programs. It
costs inference, so it runs only when asked: `MUXSY_E2E_REAL_AGENTS=1` for
every agent, or a list such as `claude,pi`. Its sandbox
(`sandbox.RealAgents`) uses the user's home directory, where their logins
and dotfiles' adapters are, and keeps tmux, the daemon and its files
private.

To record a new version of an agent, run it in a scratch tmux server
(`tmux -L muxsy-rec`) with `MUXSY_RUNTIME_DIR` pointing at a directory where
a small server takes `POST /v1/agent` on `daemon.sock`, so its reports reach
that server rather than the user's daemon. Give it extra hooks that append their
stdin to a file: Claude Code through `claude --settings <file>`, Codex through
a copy of `~/.codex` named by `CODEX_HOME`, holding its `auth.json`,
`config.toml` and a `hooks.json`. Capture each state with `tmux capture-pane
-e -p` and the cursor with `display -p '#{cursor_x} #{cursor_y}'` into
`<state>.txt` and `<state>.cursor`, replace the user's home in paths, and run
the fidelity test: where it fails, the fake or muxsy's reading needs to
follow the new version.

## Other hosts

`e2e/remote` starts another host with
[testcontainers-go](https://github.com/testcontainers/testcontainers-go): an
image (`e2e/remote/Dockerfile`) with sshd, tmux, git and mosh, into which each
container gets a Linux build of muxsy and the test's ssh key. A Linux host
also stands for supermicro. The sandbox's daemon links to it over real ssh;
`e2e/hosts` covers pairing, the merged list, changing and creating sessions
there, a host whose daemon stops, a host window over ssh and over mosh, and a
window reconnecting after its connection closes or its SSH server stops
responding without closing the socket.

OpenSSH reads `~/.ssh/config` from the user database, not from `$HOME`, so
`Sandbox.AddSSHHost` puts an `ssh` shim first on `PATH` that adds
`-F <sandbox config>` (host alias, port, key, known hosts) and passes
everything else to the real ssh.
Tests that need a container skip when no Docker is running (Docker Desktop,
OrbStack or colima locally; GitHub's ubuntu runners have one), and the mosh
test skips without `mosh`, which `make e2e`'s image has. `make e2e` starts the
other hosts beside its own container, through the Docker socket mounted in it,
and reaches them by address. On the host the mosh test publishes UDP port
60001 as itself, so it runs alone.

## Multiplexers

Each multiplexer muxsy drives is a dimension of its own. Every backend of a
real multiplexer runs `muxtest.Contract`, the floor and groups every backend
keeps, and `muxtest.Drive`, which types, pastes, presses keys, reads a screen
apart from its scrollback, checks that `Process` names the very pid the
pane's program reports, and splits a pane, each against a private server of
that multiplexer. `e2e/multiplexers` then runs each test once per multiplexer
through `sandbox.EachMultiplexer`, in a sandbox whose daemon watches it
(`sandbox.On`), with the agent tests once per fake as well.

A sandbox's `Multiplexer` gives the multiplexer a private server and config,
and makes, removes and shows sessions with the multiplexer's own commands, as
a person would: `s.NewSession`, `s.KillSession` and `s.Show`, which attaches a
client in a terminal of the sandbox's tmux server, as Zellij needs to open a
tab. A tmux server runs in every sandbox, for terminals and viewers.

`make e2e-multiplexers` runs the backends' checks and the matrix in
the image `make e2e` uses, which has tmux, Zellij and WezTerm;
`MULTIPLEXERS=zellij` narrows it. `make e2e` runs the matrix on tmux alone.
Outside the container `go test ./multiplexers/` runs the multiplexers installed and skips
the rest; `MUXSY_E2E_MULTIPLEXERS` names those that must run, and fails a test
on one that is missing. The image builds tmux from its release: Ubuntu's 3.4
escapes the control characters muxsy's tmux formats separate fields with.

## Model checking

The [verification sweep](../../verification/README.md) records which
invariants the TLA+ models check and which counterexamples are reproduced in
Go. The model checker runs separately from the Go suite; replay a
counterexample against the implementation before treating it as a bug.
`verification/verify.sh` runs every check with a pinned TLC, and the
`muxsy-verify` skill says which area covers which code and how to read a
failure.

## CI

`.github/workflows/check-muxsy.yml` runs vet, build and the unit tests on
Linux and macOS, and `make e2e` on Linux. A failed run keeps `e2e/artifacts`,
the terminal traces of the failed picker and host tests and the screenshots of
the failed web tests; the daemon logs are in the test output. Playwright's own
trace slows every web test, so it is recorded only with `MUXSY_E2E_TRACE=1`.
