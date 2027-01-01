# Seams

muxsy adds an abstraction only where it removes duplication that exists, or
where a second implementation is planned. The interfaces that result fall into
two kinds:

- **Extension seams** are where muxsy is meant to grow: another multiplexer,
  another agent, another source-control system, another store, another client.
  Each has a written contract, a place new implementations go, and a test or
  lint rule that keeps the rest of muxsy on its side of the seam.
- **Internal ports** are small interfaces a module declares for what it needs
  from another, so the two compile apart and the module tests without tmux,
  git or a daemon. They are not extension points: each has one production
  implementation, usually an adapter in `internal/daemon`, plus test fakes.

When you need a new seam, record why. A new extension seam is a decision
worth an ADR; a new port needs only a comment saying what it decouples.

## Extension seams

| Seam | Interface | Implementations | Kept honest by |
| --- | --- | --- | --- |
| [Multiplexer](#multiplexer) | `mux.Backend` + optional groups | `mux/tmux`, `mux/rex`, `mux/zellij`, `mux/wezterm`; `mux/muxtest` (tests) | each knows only its multiplexer; `muxtest.Contract`, which all pass, and `muxtest.Drive` for each real one; compile-time assertions |
| [Agent programs](#agent-programs) | `agents.Program` + optional interfaces | `agents/antigravity`, `claude`, `codex`, `devin` (two kinds), `opencode`, `pi` | the registry in `agents/kinds`; `e2e/agents` fakes registry and `TestEveryProgramMuxsyStartsHasAFake`; fidelity tests |
| [Source control](#source-control) | `vcs.VCS` | `vcs/git` | `internal/vcs/git/boundary_test.go`: nothing else runs git |
| [Store](#store) | the repositories of `internal/store` | `store/sqlite` | `internal/store/boundary_test.go`: nothing else imports `database/sql` or the driver |
| [Layout snapshots](#layout-snapshots) | `restore.Snapshots` | `store/sqlite` (`Layouts`) | `restore` holds no multiplexer id; the daemon depends on the interface only |
| [Clients](#clients) | the API: `api`, `api/apiclient` | picker, CLI, MCP | `internal/ui/boundary_test.go`; `api/doc_test.go` |
| [Enrichers](#enrichers) | `enrich.Enricher` | `enrich/project`, `enrich/review` | `enrich` imports only `snapshot` and `metadata` (import cycles forbid the rest) |
| [Forge](#forge) | `forge.Forge` | `forge/github` | `forgetest.Contract` |
| [Reaching other hosts](#reaching-other-hosts) | `command.Runner`, `host.Connector`, `relay.Transport` | `command.Local`, `command.SSH`, `host.CommandHost`; `SSHConnector`, `MoshConnector`; `relay.SSH` | only `internal/command` imports `os/exec` |
| [Config points](#config-points) | `hook.Event`, `hook.Setting`, `hook.Callback`; `hook.Runner`, `Settings`, `Caller` | declared by their owners; run by `config.Engine`, `config.Live` | the engine names no point; `cmd/muxsy/testdata/muxsy-types.lua` golden |
| [Web plugin presentation](#web-plugin-presentation) | `Plugin`, `Parts`, `Replacement` | bundled views and user plugins | `web/extensions/registry.test.tsx` and `e2e/web/plugins_test.go` |
| [Plugin runtime](#plugin-runtime) | `plugins.Runtime`, `plugins.Backend` | `plugins/luaplugin` | `plugintest.Contract` and the daemon's generation and schema checks |
| [Automation functions](#automation-functions) | the `allowed` list, `program.Functions`, `program.Config` | `daemon.programFunctions`; `config.Engine` | `cmd/muxsy/automations_test.go` |

### Plugin runtime

[ADR 0053](../adr/0053-plugin-backends-run-in-the-daemon.md) puts loading
and invoking source behind `internal/plugins`. The daemon supplies a Host,
not a Server. A runtime reports registrations without starting work, accepts
concurrent JSON calls with a deadline and caller, and releases its states
on close. Test with the same calls, failed loads, configuration, timeouts
and disposal as `internal/plugins/luaplugin`. The manager and scheduler
must not need to know a backend's language.

### Web plugin presentation

`web/extensions/contracts.ts` names the supported parts and the model each
receives. A host part has one built-in renderer and at most one replacement.
Keep route, selection and draft ownership above that boundary. Test the
original, a replacement and a failed replacement, not a plugin-specific
branch in the host. [ADR 0054](../adr/0054-plugin-authoring-feedback.md)
distinguishes this SDK from the fixture client and layout diagnostics.

### Multiplexer

`internal/mux` is everything muxsy asks of a terminal multiplexer
([ADR 0007](../adr/0007-tmux-behind-a-multiplexer-seam.md)). `internal/mux/tmux`,
`internal/mux/rex`, `internal/mux/zellij` and `internal/mux/wezterm` implement
it; init.lua's `multiplexer` picks a host's
([ADR 0028](../adr/0028-rex-is-a-second-multiplexer-picked-per-host.md),
[ADR 0039](../adr/0039-zellij-and-wezterm-are-multiplexers-too.md)). Zellij
and WezTerm provide the floor, sessions and splitting only.

- **The floor**, `mux.Backend`, is what every multiplexer must do: `Snapshot`
  (the server's `mux.Topology`: sessions, their windows and their panes, each
  with its facts, and each window's layout; a server not running has no
  sessions and is no error), `Spawn`, `Close`, `Paste` (one
  bracketed paste, no Enter), `Submit` (Enter, separately), `Keys` (named
  keys) and `Type` (text as keystrokes, unbracketed), `Capture`,
  `View` (screen rows and cursor together), `Preview` (an active pane's screen
  with colors) and `Process` (the pane's root pid). `Instance` names the
  server, and `Caps` declares the optional groups.
- **Optional groups**, each reached through a function that returns
  `ErrUnsupported` when the backend lacks it (`KeeperOf` reports it with a
  bool, since keeping clients attached is best effort):

  | Group | Function | What needs it |
  | --- | --- | --- |
  | `Sessions` | `SessionsOf` | create, kill, rename checks, pane paths, restoring sessions |
  | `ClientSwitcher` | `SwitcherOf` | switching clients, selecting windows, listing clients; a client's current session, which Rex leaves empty |
  | `Splitter` | `SplitterOf` | worktree layouts, restoring a window's panes |
  | `Attacher` | `AttacherOf` | another host's window attaching here |
  | `HostWindows` | `HostWindowsOf` | windows onto other hosts |
  | `PeerSessions` | `PeerSessionsOf` | showing another host's sessions in this host's clients, which reach its server themselves (Rex) |
  | `Events` | `EventsOf` | change hooks or a change stream, so refreshes need not wait for the poll: a `mux.Change` carries a command to run and a function to call |
  | `BootID` | `BootIDOf` | telling a restarted server from the old one, for hooks and for pinning the saved layout |
  | `PaneRecovery` | type assertion | guarded retry, shell or dismissal of a failed managed launch |
  | `ClientKeeper` | `KeeperOf` | keeping clients attached when a session dies |
  | `SessionNamer` | `StoredName` | a session's name as the multiplexer will keep it, which claiming a free name compares; tmux rewrites `.` and `:` |
  | `Terminals` | `TerminalsOf` | streaming a pane to the browser's live terminal and typing into it: tmux through a control-mode client, Rex through its data connection. A stream is never one of `Clients`; it sizes its pane's window only while the browser types (`Fit`) |
  | `Guarded` | `GuardedOf` | writing to a pane only while it shows the screen the caller read, checked and written in one step of the multiplexer: delivery's paste and `agent.input`. tmux evaluates an `if-shell -F` condition on the cursor and on each distinct line's row; Rex has none, and those writes go unguarded |

- **What muxsy decides from the seam.** Whether a host saves and restores
  layouts is `mux.Restorable`: a multiplexer that brings its own sessions back
  declares `Caps.RestoresItself` (Rex), and one with no boot id or no
  sessions of split panes cannot have its layouts pinned or rebuilt (Zellij,
  WezTerm); the refusal says which. `mux.NoClient` is the `ClientID` of no
  terminal, which no multiplexer names one. Code outside `internal/mux` and
  the composition root (`cmd/muxsy/multiplexer.go`) never names a
  multiplexer, nor branches on which one a host runs: it asks `Caps`, a
  group's function or these, and compares multiplexers only as names, as
  telling another host's from its own. `api.CallerFrom` and
  `api.CallerVariables`, the client contract, are the one other place that
  names them.
- **Rules.** Nothing outside `internal/mux/<name>` knows that multiplexer's
  commands, formats or option names, nor where its executable is. No shell strings cross the seam. Durable state lives in the store. tmux uses a pane-local launch ID and PID
  only as a replacement guard, never to reconstruct a launch.
- **Adding one.** Write `internal/mux/<name>` implementing `Backend` and
  whichever groups it can, declare them in `Caps`, add `var _ mux.Backend =
  (*Backend)(nil)`, run `muxtest.Contract` and, with sessions and splitting,
  `muxtest.Drive` against it on a private server, and add it to `backendFor`
  and init.lua's `multiplexer` in `cmd/muxsy/multiplexer.go`. Add it to the
  e2e sandbox's `Multiplexers` and to `e2e/Dockerfile`, so
  `make e2e-multiplexers` runs the end-to-end matrix on it. A feature missing a group fails with
  `ErrUnsupported`. Keep `mux/muxtest` implementing every group and passing
  `muxtest.Contract` as tmux does, since the daemon's tests run on it: a
  behaviour the contract does not check, muxtest may simplify. Register caller
  detection and the environment to strip in `api.CallerFrom` and
  `api.CallerVariables`. Agent adapters use Muxsy's reporting helpers, so a
  new multiplexer needs no changes in the agent packages. `Process` must name
  the pane's root exactly: the daemon only accepts reports from its process
  tree. The multiplexer’s boot id and events support layout pinning and prompt
  refreshes.
- **What the topology must hold.** `Snapshot` builds the `mux.Topology` in
  whatever way the multiplexer's commands allow. A session's `Created`
  tells a reused id apart; one that cannot report it leaves it empty, and an
  id it reuses is then taken for the session that had it. Pane `Rect`s need
  only place panes in cells, touching or with a border between them. A window's
  `Tree`, when the multiplexer has a native one, must hold each of the
  window's panes exactly once, or `Window.Layout()` ignores it and derives one
  from the rectangles, else an even row.

### Agent programs

`internal/agents/program.go` is what muxsy needs of a coding agent
([ADR 0010](../adr/0010-agent-state-from-the-agents-own-hooks.md)):

| Interface | | Contract |
| --- | --- | --- |
| `Reporter` | required | fold lifecycle reports into state: begin and end turns, wait on approvals and questions, exit. The tracker handles [selection-only reports](agents.md#reported-model-and-effort) separately. |
| `Features() agents.Features` | optional | Advertise observations independently of current values and opt in to tuning a saved conversation. Only the program knows which native reports and launch arguments it supports. |
| `Prompt` | required | from a screen `View`, whether a message can be typed: idle, a draft, a dialog |
| `Replies` | required | the latest answer, read from the program's session file |
| `DialogReporter` | optional | a program reports its own questions between turns, so an unrecognized editor is not a question |
| `Adapter` | required | the hooks or extension, printed by `muxsy agent adapter` |
| `Hooks` | optional | a command hook's stdin as a report, for `muxsy internal agent-event` |
| `ScreenWatcher` | optional | what reports leave out, read from the screen, labelled as screen-sourced |
| `Launcher` | optional | the command that starts it, for spawn |
| `MCPServer` | optional | arguments giving one run of it muxsy's MCP server |
| `Tuner` | optional | its effort levels, in its own words, and its model and effort flags |
| `ModelLister` | optional | its models and their efforts, read from its own program's listing |
| `SkillLister` | optional | skills discoverable from the host's files for a directory, with native insertion text; no program or extension runs |
| `SetupChecker` | optional | for `muxsy doctor`, whether its own config files report to muxsy and register its MCP server |
| `Resumer` | optional | its command rewritten to resume a conversation (`agents.Conversation`: its session id and session file), for restore; `agents.CanResume` asks whether it can |
| `IDResumer` | optional | the program finds a conversation by its ID in a store of its own; `agents.CheckResumable`, which restart and restore ask, then needs no session file |
| `Forker` | optional | its command rewritten to start a copy of a conversation in a directory, after putting in place what it needs to find it there, for a fork |
| `HookImporter` | optional | whether a hook written for another program, run with this environment, was its run, with its own payload: `agent-event` reports it as this program's |
| `ScreenOnly` | optional | it reports nothing: its `ScreenWatcher` runs its turns and its pane's process stands for it as a caller ([ADR 0039](../adr/0039-a-program-that-reports-nothing-is-followed-from-its-screen.md)) |

- **Rules.** Agent-specific knowledge (event names, tool names, screen text,
  session-file formats) lives only in that agent's package. Code elsewhere asks
  an interface, or an optional one with a type assertion, and never branches on
  `Kind`. A program that differs gets a method in its package. Adapters do not
  interpret multiplexer environment variables. `muxsy internal agent-event`
  resolves the caller for hooks; extensions can ask `muxsy internal agent-context`
  for the pane and socket without contacting or starting the daemon.
- **Adding one.**
  1. Write `internal/agents/<name>` with its adapter file and recordings of the
     real program in `testdata`, and add a line to `internal/agents/kinds`.
  2. Write `e2e/agents/<name>` implementing `agents.Agent` (its fake, adapter
     path, MCP arguments, recordings and recorded states), and add it to
     `e2e/agents/fakes`. The fake binary runs the fake whose command, the
     program's `Launcher`, its arguments start with, so two kinds can share
     an executable, as `devin` and `devin --cloud` do.
     `TestEveryProgramMuxsyStartsHasAFake` fails until this exists.
  3. `e2e/agents/fidelity_test.go` checks the fake reads as the recording.
  4. Document installation in the [user guide](../user-guide.md#agent-state).

### Source control

`vcs.VCS` speaks in Repo, Worktree and Line terms: find a checkout, read its
state, tell whether a line exists, resolve what to check out, add and remove
working copies, list them, check for changes, delete lines, merge and rebase
([ADR 0015](../adr/0015-muxsy-owns-worktrees.md)). Git is the only
implementation. A jj implementation is the case the seam was shaped for, but no
registry exists until a second system does.

- **Rules.** Only `internal/vcs/git` runs git, enforced by
  `internal/vcs/git/boundary_test.go`. Callers use `vcs` types; "branch" stays
  inside the git package. The implementation runs none of a repository's own
  hooks. Conflicts come back as `vcs.ConflictError`.
- **Adding one.** Write `internal/vcs/<name>`, with a `Kind`. Where muxsy picks
  the implementation, choose by what `Find` reports for the directory.

Local review is a separate capability, `comparison.Source`, supplied by
`git.LocalReviews` on the owning host. `comparison.OpenWorktree` binds a
review to an immutable base and a live checkout. `OpenPinned` binds two
opaque versions supplied by the owning host; it is not a client revision
selector. Only the right side of a `vcs.Range` can be live. The comparison
package owns stable identity, search and full-context policy. The backend
resolves versions, enforces path and content limits, and computes patches.
For pinned reads Git requires local commit or tree IDs, ignores replacement
objects, and reads attributes from the target tree. Search inspects blob
modes and sizes before reading bounded batches of after-side text, without
using checkout files, changing branches or fetching missing objects.
Neither `vcs.VCS` nor the agent interfaces require review support.

`git.LocalReviews` also supplies `vcs.FileSource` for live browsing. It
streams Git candidates (tracked and non-ignored untracked) for search.
Directory and fuzzy pages reject missing files, links and non-regular files. It opens bounded text beneath
the checkout root without following symlinks. Files uses no comparison
handle or user-supplied revision.

### Store

`internal/store` declares one small repository interface per aggregate
(`Sessions`, `Pairings`, `Worktrees`, …), and `internal/store/sqlite` implements
them over one SQLite database
([ADR 0024](../adr/0024-state-lives-in-sqlite-behind-repositories.md),
[store.md](store.md)).

- **Contract a replacement keeps.** A write is atomic and durable before it
  returns. Ids and counters are never reused. A record that is gone is
  `store.ErrNotFound` where the interface says so. Every call takes a context.
- **Adding one.** Implement the interfaces in a package of its own, as
  `internal/store/sqlite` does, and wire them in `cmd/muxsy/daemon.go` and
  `daemontest.DepsFrom`. Tests of a package that `sqlite` imports, such as
  `restore` and `worktrees`, use an in-memory fake instead.

### Layout snapshots

`restore.Snapshots` keeps the layouts a host saves: `Save` the current boot's,
`Current` it, `Pin` it as the last run's when the multiplexer restarts,
`Previous` and `Discard` that pin
([ADR 0021](../adr/0021-layouts-are-saved-in-their-own-file-and-the-last-boots-is-pinned.md),
[restore.md](restore.md)). The database keeps them as two rows of its `layouts`
table.

- **Contract a replacement keeps.** Each write is atomic and durable. `Pin` moves
  the current layout aside, replacing any earlier pin, and leaves none current;
  `Save` never touches the pin. A layout that cannot be read is an error naming
  it, never an empty layout.
- **Adding one.** Implement the five methods and choose it in
  `cmd/muxsy/daemon.go`.

### Clients

The API is the seam between the daemon and everything that shows or drives
it ([ADR 0002](../adr/0002-clients-require-the-daemon.md),
[api.md](../api.md)). A new client is a package under `internal/ui` that uses
only `api` and `api/apiclient`, or, as the web page in `web/` is, a program
that speaks the same API over the network listener. A client that needs
more gets a new API method, which is a protocol change.
`internal/ui/boundary_test.go` holds the import rule, and `api/doc_test.go`
holds `api.md` to every method.

The CLI and the MCP tools mirror the daemon's methods on purpose, noun first
(`muxsy agent send`, `agent_send`, `agent.send`). Every agent-permitted
CLI workflow has an MCP equivalent. The test allows only explicit
[human decisions](../user-guide.md#agents-over-mcp) to omit a tool for a
registered command. `cmd/muxsy/parity_test.go` holds the three
together. It has one row per daemon method, naming the commands (from
`cli.Commands`) and tools that call it, or why a side has none. It fails when
a method, command or tool is in no row, or a row names one that does not
exist, so any gap is deliberate and says why. `TestEveryCLICommandHasDiscoverableHelp`
checks that each registered command is reachable through its parent’s help.

### Enrichers

An `enrich.Enricher` adds data the raw tmux row lacks, looked up per session
on the session's host. Its answer writes only the data it owns, so Enrichers
merge independently and one failing leaves the others' data alone. Enrichers
of one lookup share slow reads through `enrich.Shared`. `enrich` imports only
`snapshot` and `metadata`, so any package can define one, and only the
composition root (`newServer`) lists them. An answer that must be there at
startup arrives through the session's cached settings, never by widening the
tmux snapshot.

### Forge

`internal/forge` holds a `Review` and the `Forge` that has it, in words any
review host has ([ADR 0049](../adr/0049-a-forge-is-an-implementation-detail.md)).
`Forge` is `Owns` (whether it hosts a remote) and `OfLine` (the review of a
`vcs.State`'s line). The rest are optional groups:

| Group | Does | What needs it |
| --- | --- | --- |
| `Parser` | reads a review a person names, by label or address | `--review`, **Start from** |
| `Heads` | says what to fetch to work on a review, and what it calls one | the same; a client offers a review only for a forge with `Parser` and `Heads` |
| `Comparer` | says which published versions a review compares | the Published and Everything comparisons |

`forge.Set` is the forges `cmd/muxsy` lists. The first that owns the remote
answers; without one there is no review, and a request for one gets
`ErrNone` or `ErrUnsupported`. `forge/github` runs `gh`. It owns `github.com`,
an ssh alias such as `github.com-work`, and `$GH_HOST`. A branch that tracks a
pull request's ref is that pull request's. Otherwise one open pull request must come from that
branch of the repository, or of the fork the branch tracks. A fork's branch that
this one does not track is no match, whatever its name. Every request names the
server the checkout came from, and a line that tracks another server has no
review.

`forgetest.Contract` holds every forge to the same rules, and
`internal/forge/boundary_test.go` fails when code elsewhere names GitHub. The
end-to-end suite's muxsy also has a forge that is not GitHub (`SetReview`).

`comparison.OpenPublished` requires optional `comparison.Ancestry`.
It asks for a unique common ancestor against the published or local tip.
For a local target it first verifies that the published head is an ancestor
and rechecks the local branch, upstream and tip on reads. Git uses local
history without lazy fetching or replacement objects. The forge never
chooses the comparison endpoints.

### Reaching other hosts

- **`command.Runner`** runs a command and returns its output. An
  `InputRunner` can also pass stdin without putting it in argv.
  A `Converser` holds a conversation with a long-running command, writing
  its stdin while reading its lines, as a tmux control-mode client needs.
  `command.Local` runs it here, `command.SSH` through a fresh SSH
  connection, and `host.CommandHost` on a named host. Only `internal/command`
  imports `os/exec`.
- **`host.Connector`** builds the command that gives another host's program
  this terminal: `SSHConnector`, or `MoshConnector`, which falls back to ssh
  when mosh cannot start there.
- **`relay.Transport`** is how a relay link reaches a peer's daemon: `Ensure`
  it runs, mint a pairing `Code`, and `Tunnel` to its port. `relay.SSH` is the
  only one. A tailnet-direct transport would be another.

### Config points

The places init.lua changes muxsy are declared by the package that owns
them, with `hook.NewEvent`, `hook.NewSetting` and `hook.NewCallback`, and listed
in `cmd/muxsy/config.go` ([config.md](config.md),
[ADR 0014](../adr/0014-lua-config-runs-in-the-daemon.md)). Packages fire events
through `hook.Runner`, read settings through `hook.Settings` and call
callbacks through `hook.Caller`. `config.Engine` and `config.Live`
implement all three, and a nil runner has no hooks, which is what tests use.
`internal/hook` imports nothing of muxsy's, so any package can declare a
point without depending on the engine.

### Automation functions

What a Lua program can reach is the `allowed` list in
`internal/automations/program/functions.go`: each entry is a Lua name, its
call, and its signature and description for `muxsy config types`. The list
calls `program.Functions`, which `daemon.programFunctions` implements over the
daemon's routes, so cross-host calls route as clients' do. A config program is
called through `program.Config` (`config.Engine.CallFunction`). Adding a
function takes an entry, a method on `Functions` and its daemon
implementation. `cmd/muxsy/automations_test.go` requires the configuration
reference and MCP `automation_add` description to name it
([automations.md](automations.md)).

## Internal ports

Each is declared by the module that needs it. The daemon's adapters implement
them in production, and test fakes implement them in that module's tests.

| Port | Declared by | For | Implemented by |
| --- | --- | --- | --- |
| `delivery.Book`, `delivery.Agents` | delivery | the send ledger, saved before each step; agent state | `daemon.StoreBook`; `agents.Tracker` |
| `automations.Book` | automations | saving the engine's state | a store update in `daemon.newAutomations` |
| `lifecycle.Blocks`, `Viewers`, `Worktrees`, `SnapshotLoader` | lifecycle | what a removal checks, parks and releases | `daemon.Sessions`, `daemon.Viewers`, `worktrees.Manager`, `snapshot.Loader` |
| `spawn.Worktrees` | spawn | creating and finding worktrees | `worktrees.Manager` |
| `worktrees.Launcher`, `worktrees.Sessions` | worktrees | starting agents in panes it lays out; removing and filing sessions | `spawn.Spawner`; `daemon.WorktreeSessions` |
| `snapshot.TopologySource`, `snapshot.Source` | snapshot | one host's multiplexer; it with the settings kept for its sessions | `host.CommandHost`; `daemon.Sessions.Source` over it |
| `metadata.ValueStore`, `SessionHost` | metadata | a session's cached settings and checkout state | the daemon's host adapters |
| `conversation.Sources` | conversation | an agent's program, the sends it took and its latest reply | `agents.Tracker`, `delivery.Deliverer`, the daemon's reply cache |
| `daemon.waitSends`, `daemon.waitAgents` | the daemon's waiter | what a wait reads of sends and agents, so its lifecycle tests without a Server | `delivery.Deliverer`, `agents.Tracker` |
| `daemon.Snapshots`, `daemon.Lifecycle`, `daemon.peers` | daemon | the snapshot, session operations, the relay | `snapshot.Loader`, `lifecycle.Manager`, `relay.Relay` |
| `relay.Tokens`, `relay.Caller` | relay | peer tokens; one call to a peer | `cmd/muxsy.storeTokens`; `apiclient.Client` |
| `core.Daemon`, `core.Opener` | picker core | everything the picker asks the daemon; opening a review | `picker.daemonAPI` over `apiclient`; `command.Browser`. `coretest` fakes the daemon. |

A port gains a second production implementation only by becoming an
extension seam, with the contract and enforcement above.
