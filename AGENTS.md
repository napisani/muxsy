# muxsy

A per-host daemon for tmux sessions and coding agents, and its clients: the
picker, the CLI commands and the MCP server. Read `CONTEXT.md` for the domain
words, and `docs/api.md` before changing anything a client sees.

The code is the source of truth, and the docs describe it as built:
- `docs/architecture/`: one page per subsystem. Read the page for the
  subsystem you change, and update it in the same change when its structure,
  flows or rules move. Read `seams.md` before adding an interface or an
  implementation of one: it says which seams are extension points and which
  are internal ports.
- `docs/domain/`: lifecycles, states and invariants. Update the page when a
  state or an invariant changes.
- `docs/adr/`: why things are as they are. Read the ADR before reversing what
  it records. A new decision that is both hard to reverse and surprising
  without its reason gets the next numbered ADR; a reversed one gets
  `Superseded by ADR NNNN` under its title.
- `docs/future-features.md`: features not yet built. Remove an entry in the
  change that ships it.
- A new daemon method, CLI command or MCP tool gets its row in
  `cmd/muxsy/parity_test.go`: the commands and tools that call the method, or
  why a side leaves it out. Daemon-facing CLI commands are listed in `cli.Commands`.
  For CLI changes in either `cmd/muxsy` or `internal/ui/cli`, follow
  [the CLI help contract](internal/ui/cli/AGENTS.md).
- `internal/agentdocs/` holds the guides agents read through `docs_read`
  before they extend muxsy. Update the guide in the change that alters what it
  teaches: a widget's document, its `muxsy` object, its look or its limits.
  `e2e/web` runs the widget guide's examples, each an `html` block followed by
  its `json` data.
- `CONTEXT.md` when a domain word is added or changes meaning; the README
  for anything a person runs or configures; the MCP server's `Instructions`
  and tool descriptions (`internal/ui/mcp`) for anything an agent calls. Tests hold some of these: `api/doc_test.go`,
  `cmd/muxsy/automations_test.go`, and the golden files `e2e/mcp/testdata/tools.json`
  and `cmd/muxsy/testdata/muxsy-types.lua`.

## Configuration and agent workflows

Follow [ADR 0044](docs/adr/0044-declare-settings-and-store-references.md):
declare reproducible settings in Lua, store operational references and
handle removed definitions without losing them. Muxsy never edits Lua.
Design CLI help for people. Cover every agent-permitted workflow in MCP
without CLI fallback; document human-only exceptions in the parity table.

## Layout

- `api` is the contract between the daemon and its clients and imports
  nothing else of muxsy's; `api/apiclient` is the Go client. A change to
  either is a protocol change: bump `api.Current` (a minor version only adds)
  and `PROTOCOL` in `web/api/contracts.ts`, and update `docs/api.md`. Tests hold
  the page to the version, and the document to it and every method and event.
- `internal/daemon` serves the API. Its own types become the API's in
  `internal/daemon/wire.go` and nowhere else.
- `internal/ui/...` are the clients. They reach the daemon only through
  `api` and `apiclient`; `internal/ui/boundary_test.go` enforces it, so a
  client needing more means a new API method.
- `web/` is the browser client (React, Bun, CSS modules), built into
  `internal/webui/dist` and embedded; read `web/AGENTS.md` before changing it.
  `make build` builds it first, and `make web-check` typechecks, lints, tests
  and builds it.
- `native/` is the native apps, a module of its own; read `native/AGENTS.md`
  before changing it.
- Agent-specific code lives only in each agent's own package: in muxsy,
  `internal/agents/{claude,codex,pi}` behind the `agents.Program` interfaces,
  registered in `internal/agents/kinds`; in the end-to-end tests,
  `e2e/agents/{claude,codex,pi}` behind `agents.Agent`, registered in
  `e2e/agents/fakes`. Code elsewhere never switches or branches on an
  agent's name: it asks the interface, or an optional interface such as
  `agents.Approver`, and a program that differs gets a method in its
  package. A new agent needs both packages; a test fails until it has the
  second. For Pi adapter changes, follow `web/AGENTS.md` for Effect and
  rebuild the embedded extension with `bun run build:adapter` in `web/`.
  Commit the generated extension with its source; Go-only builds embed it.
- Only `internal/command` imports `os/exec` in muxsy's own non-test code,
  and only `internal/vcs/git` runs git (`internal/vcs/git/boundary_test.go`);
  everything else asks the `vcs.VCS` interface in Repo, Worktree and Line
  terms.
- `internal/worktrees` owns a worktree's lifecycle; a repo's `.muxsy.lua` is
  read through `internal/repoconfig`, only once trusted, and evaluated by
  `internal/luavm`, which `init.lua`'s engine shares.

## Testing

When a TUI task changes, exercise the same outcome in the bundled web UI and update the [client parity checklist](docs/client-parity.md) with both E2Es. Reviewers check actions from empty states as well as populated lists. Record intentional client differences and owner-only operations; never relax daemon policy to match a control.

Before adding a test, follow [Choosing a test](docs/architecture/testing.md#choosing-a-test).
Check the core promise where it is decided and user-visible behavior on the real
surface. Read the harness guide before adding a driver or fake.

The end-to-end suite is the `e2e` module, a Go module of its own beside
muxsy's, on the same Go version; change both `go.mod` files together. Run
`make update-vendor-hash` after changing the main module's dependencies. Each
test builds its world with `sandbox.New(t)`: its own directories, daemon and
tmux server, and a check that nothing it started outlives it. Every
package's `TestMain` calls `sandbox.Main`, which builds muxsy and the fake
agents once.

- Reach tmux through `sandbox.Tmux` or `sandbox.Command("tmux", ...)`, which
  go to the sandbox's private server: the user's own tmux server and daemon
  stay untouched.
- Wait for a state with `sandbox.Eventually` or by reading events; a fixed
  sleep is a flaky test.
- A CLI behaviour is a testscript script in `e2e/cli/testdata`, each run in
  a sandbox of its own (`$MUXSY_CONFIG` is its `init.lua`).
- A terminal behaviour, such as the picker's, is a test in `e2e/picker`
  driving `tui.Attach`: a real terminal running a tmux client. Wait on the
  screen with `Expect` and `ExpectGone`. A failed test leaves tui-test's
  trace (`trace.md`, a recording) under `e2e/artifacts/<test>`; read it.
- A web page behaviour is a test in `e2e/web` driving `browser.Open`:
  Playwright's Chromium paired with the sandbox's daemon through `muxsy web`,
  whose config must start with `browser.Listen`. Find elements as a screen
  reader would (`Role`, `Fill` by label, `Choose`) and wait with `Expect`,
  `ExpectIn` and `ExpectRoute`. The package's `TestMain` calls
  `browser.Main`; `make e2e` builds the page first. On NixOS, use the
  [Chromium library setup](docs/architecture/testing.md#one-driver-per-surface).
  A failed test leaves a screenshot under `e2e/artifacts/<test>`, and a
  Playwright trace with `MUXSY_E2E_TRACE=1`.
  When the picker gains a behaviour the page has too, test it on both.
- Agents in tests are the fakes in `e2e/agents`, driven by directives in a
  prompt (`[slow 3s]`, `[ask]`, `[question]`, `[fail]`); agent flows are in
  `e2e/orchestrate`, run for each of `fakes.All()`. A test that expects
  something of one program, such as the arguments it is started with, asks
  its `agents.Agent`; add the method there, implemented by every program. When an agent's screen or reports change, re-record it
  as the testing plan says and make `e2e/agents/fidelity_test.go` pass. The
  real agents run only in `e2e/conformance`, when
  `MUXSY_E2E_REAL_AGENTS` asks: they cost inference.
- Worktree flows are in `e2e/worktrees`, against real git repos the test
  makes in the sandbox's home; a fake `gh` answers pull-request lookups.
- Each multiplexer is a test dimension: a backend of a real multiplexer
  passes `muxtest.Contract` and `muxtest.Drive`, and a promise a person sees
  on every multiplexer is a test in `e2e/multiplexers`, run per multiplexer
  through `sandbox.EachMultiplexer`. `make e2e-multiplexers` runs both in a
  container holding tmux, Zellij and WezTerm, which need not be installed.
- Another host is a container from `remote.Start`, reached over real ssh
  by the name it is given; tests in `e2e/hosts` use one. They need Docker
  and skip without it.
- When a test fails, read the daemon log it prints before changing code.

Run `make test` for the unit tests and `make e2e` for the end-to-end suite,
which takes under two minutes in Docker (it needs Bun here). While working,
run a part: `make e2e ARGS='./picker -run TestQCloses'`, with `-count=20` to
see how often a test fails. `make e2e-multiplexers` runs the multiplexer
matrix. The manual GitHub check runs the unit and end-to-end suites. A wait in
muxsy that decides what it does next goes through `internal/pace`, so tests do
not sit through it; a timeout that bounds a failure does not.

`make lint` runs every anti-slop-go rule over muxsy and its e2e module. Fix
a finding rather than escaping it; where a justification is the honest
answer, write the comment the rule names (`SAFETY:`, `PANICS:`,
`CONTRACT:`). Only the Lua boundary (`internal/hook`, `internal/luatypes`)
may import reflect.
