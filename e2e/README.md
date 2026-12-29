# muxsy end-to-end tests

These tests run the real `muxsy` binary against a real tmux server, real
terminals, real ssh and git, and check what a person or a script would see.
Only the agent programs (fakes) and other hosts (Docker containers) are
stand-ins. How the harness works is in
[`../docs/architecture/testing.md`](../docs/architecture/testing.md).

This directory is a Go module of its own (`github.com/napisani/muxsy/e2e`),
which reaches muxsy's packages through a `replace` of `..`. Keep its Go
version equal to muxsy's.

## Running

From `pub/muxsy`:

```sh
make e2e                      # the whole suite, in Docker, under two minutes
make e2e ARGS='./picker'      # one package
make e2e ARGS='./picker -run TestQCloses -count=20'   # one test, repeated
make e2e-native               # on this machine, much slower on a Mac
```

`make e2e` needs Docker and Bun. The first run builds the image and fills
Go's caches, which takes several minutes.

From the monorepo root, `make test-e2e FILTER=muxsy` does the same. Neither
is part of `make check`.

To run tests on this machine, run a package from this directory. Running
inside tmux is fine: the sandbox unsets `TMUX` before it starts anything, so
your own tmux server and daemon are never touched.

```sh
cd pub/muxsy/e2e

go test -count=1 ./daemon/        # the daemon's API
go test -count=1 ./cli/           # the muxsy command line
go test -count=1 ./picker/        # the picker, in a real terminal
go test -count=1 ./web/           # the web page, in a real browser (make web first)
go test -count=1 ./mcp/           # the MCP server agents use
go test -count=1 ./orchestrate/   # spawning, messaging and waiting on agents
go test -count=1 ./worktrees/     # making, setting up, merging and removing worktrees
go test -count=1 ./agents/        # the fakes' screens and hooks match the recorded real programs
go test -count=1 ./hosts/         # other hosts, over ssh and mosh
go test -count=1 ./multiplexers/  # once per multiplexer installed here

go test -count=1 -run TestEscapeClosesThePickerWhereItWas ./picker/   # one test
go test -count=1 ./cli/ -run TestScripts/session                      # one CLI script
```

| Kind | Needs |
| --- | --- |
| all | Go, tmux, git |
| picker | the tui-test engine, downloaded on first use |
| web | the page built (`make web`); Playwright's Chromium, downloaded on first use |
| orchestrate, agents, multiplexers | Node 22.18 or later, for the Pi fake |
| multiplexers | each multiplexer it runs; `make e2e-multiplexers` runs them all in Docker |
| hosts | Docker running; skipped without it |
| hosts, mosh test | `mosh` on `PATH`: `nix shell nixpkgs#mosh -c go test -count=1 ./hosts/` |

### The real agents

`conformance/` runs the same scenarios against the real Claude Code, Codex,
Devin, Devin Cloud and Pi, in your home directory with your logins and adapters. It costs
inference, so it runs only when asked:

```sh
MUXSY_E2E_REAL_AGENTS=1 go test -count=1 ./conformance/           # every agent
MUXSY_E2E_REAL_AGENTS=claude,pi go test -count=1 ./conformance/   # some
```

The programs must be logged in, and Codex must trust muxsy's hooks: when it
says hooks need review, open `codex`, run `/hooks` and trust them. The test
will not do that for you, since it changes your Codex settings.

## Layout

| Directory | What it is |
| --- | --- |
| `Dockerfile`, `run.sh` | What `make e2e` and `make e2e-multiplexers` run in, and what they run there |
| `build/` | Builds what every package's sandboxes share, once per `make e2e` |
| `sandbox/` | Each test's own world: the built binary, private directories, a multiplexer server (tmux unless `sandbox.On` picks another), a daemon, and a check that nothing outlives the test |
| `tui/` | A real terminal running a tmux client, driven by [tui-test](https://github.com/microsoft/tui-test) |
| `remote/` | Another host: a container with sshd, tmux, git, mosh and a Linux muxsy |
| `agents/` | What the tests know of each agent program, and the fakes that stand in for them |
| `daemon/` | Tests of the daemon's API, through `apiclient` |
| `cli/` | testscript scripts for the command line, in `cli/testdata/*.txtar` |
| `picker/` | Tests of the picker, opened in its tmux popup |
| `browser/` | A real browser on a sandbox daemon's page, paired through `muxsy web`, driven by [Playwright](https://playwright.dev) through playwright-go |
| `web/` | Tests of the web page, in Chromium |
| `mcp/` | Tests of `muxsy agent mcp` through an MCP client; the tool list's golden file is `mcp/testdata/tools.json` |
| `orchestrate/` | Agent flows, run once for each agent program |
| `worktrees/` | Repos and worktrees: trust, layouts, setup, removal, merges, pull requests (a fake `gh`) |
| `hosts/` | Linking to another host, its sessions, and windows onto it |
| `multiplexers/` | The daemon, CLI and fake agents once per multiplexer |
| `conformance/` | The real agents, when asked |

Each test package's `TestMain` calls `sandbox.Main`, which builds muxsy and
the fake agents once for the package.

## Writing a test

Put it in the package for the surface that shows the behaviour, and start
from `sandbox.New(t)`.

- **Daemon:** call the API with `s.Client()`; wait for a state with
  `s.Eventually`, never a fixed sleep.
- **CLI:** add a `.txtar` script to `cli/testdata`. Each script gets a
  sandbox of its own; `$MUXSY_CONFIG` is its `init.lua`.
- **Picker:** `tui.Attach(t, s, session)` opens a terminal on a session;
  press the bound key, then `Expect` and `ExpectGone` text on screen.
- **MCP:** `connect(t, s)` starts `muxsy agent mcp` and returns a client
  session. When the tool list changes, run
  `go test ./mcp -run Golden -update` and review the diff.
- **Agents:** start a fake with `muxsy agent spawn`. Its prompt says how it
  answers: `[slow 3s]` works three seconds, `[ask]` asks approval (Enter
  approves, Escape denies), `[question]` asks a question, `[fail]` fails the
  turn; anything else gets `ok: ` and the prompt's first line.
- **Multiplexers:** run a test once per multiplexer with
  `sandbox.EachMultiplexer(t, func(t, s) {...})`, and make, remove and show
  sessions there with `s.NewSession`, `s.KillSession` and `s.Show` rather
  than one multiplexer's commands.
- **Other hosts:** `remote.Start(t, s, "name")` starts a container that `s`
  reaches over ssh as `name`. List it in `init.lua`'s `hosts` with
  `s.WriteConfig`.

Never branch on an agent's name. Ask its `agents.Agent`, or an optional
interface such as `agents.Approver`. When one program differs, add a method
that every program's package implements. A new agent program is a package
under `agents/` implementing `agents.Agent` and a line in `agents/fakes`.

When the real programs change how they draw their screens or what they
report, re-record them as the testing plan says, then make
`agents/fidelity_test.go` pass.

## When a test fails

- The test prints the daemon's log and what each tmux pane shows. Read them
  first.
- A failed web test leaves a screenshot under `artifacts/<test>/`. Run it
  again with `MUXSY_E2E_TRACE=1` for Playwright's trace.
- A failed picker or host test leaves tui-test's trace under
  `artifacts/<test>/`: `trace.md` describes the failure, and `current.txt`
  holds the last screen. Set `MUXSY_E2E_ARTIFACTS` to write traces
  elsewhere. CI uploads this directory when a run fails.
- A failed conformance test prints the real agent's screen.
- Nothing a test starts should outlive it. A test that leaves a process
  behind fails. To look for leftovers, run
  `ps eww -ax | grep MUXSY_RUNTIME_DIR=/tmp/mxe` and `ls -d /tmp/mxe*`.
