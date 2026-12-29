# Saving and restoring layouts

`internal/restore` saves each host's sessions as they change and rebuilds them
after the multiplexer restarts. Why it is built this way is in
[ADR 0021](../adr/0021-layouts-are-saved-in-their-own-file-and-the-last-boots-is-pinned.md)
and [ADR 0022](../adr/0022-restore-is-a-command-and-starts-only-what-initlua-lists.md).
A Rex host's daemon has no `Layouts` and saves nothing: Rex restores its own
sessions, and `restore.run` and `restore.discard` are refused there
([ADR 0028](../adr/0028-rex-is-a-second-multiplexer-picked-per-host.md)).
Nor does a Zellij or WezTerm host's: neither names a run of its server, which
a pinned layout needs
([ADR 0039](../adr/0039-zellij-and-wezterm-are-multiplexers-too.md)).

## What is saved

A `restore.Saved` is one host's layout at one moment, in muxsy's own terms:

- the multiplexer run it describes (`BootID`) and when it was taken;
- each session's name, category and removal block (not its alert, which is
  transient, nor its short id, which is never reused);
- each session's windows in order, with the saved active one marked and its
  size in cells, since a split's percentage needs room: a restored session is
  made as large as its largest window, and a detached session otherwise takes
  tmux's 80x24;
- each window's panes as a **pane tree**: a pane, or a split into two parts
  with the second part's percent of the whole, beside the first
  (`Horizontal`) or below it. It holds no multiplexer id;
- each pane's directory, the name of its foreground program, whether it was
  the active pane, and the agent muxsy tracked in it: its kind, its
  conversation id and its session file.

The tree is `mux.Window.Layout()` of each window of the `mux.Topology`: the
multiplexer's own split tree when its adapter supplies one, else one derived
from the panes' rectangles. The derivation cuts the window along a line no
pane crosses, columns before rows, and recurses; panes may touch or have a
border between them, as tmux draws. Panes no run of cuts explains, such as
those of a zoomed window, come back as an even row in screen order, so none is
lost. Percentages are approximate: nested layouts do not come back to the
cell.

## Saving

```mermaid
flowchart LR
  refresh["Server.refresh<br/>(change hook or poll)"] --> capture["restore.Capture<br/>topology + settings + agents"]
  remove["Successful session.remove"] --> capture
  capture --> saver["restore.Saver"]
  saver -->|"checkpoint, or changed<br/>and stood still 3 s"| current[("layouts: current")]
  saver -->|"boot id changed"| pin[("layouts: previous")]
```

`keepLayout` runs at the end of every refresh, so a layout is saved as the
multiplexer changes, and a directory change, which no hook reports, is caught
by the poll. It reads the panes, drops the daemon's own `_muxsy_` sessions (a
session a `session.listing` hook hides is saved: it exists),
adds each session's settings from the store and the agent the tracker has in
each pane (not one that has exited), and gives the result to the `Saver`.
Topology reads are bracketed by the boot ID (`mux.BootID`) so a capture
spanning a restart is discarded. On macOS, tmux can report `lig` for panes
wrapped by Lig. The tmux adapter uses the application name that Lig
advertises through `ps`, so the allowlist matches the application instead.

The `Saver` keeps the rules that make a saved layout safe to restore from:

- **A successful explicit removal checkpoints the remaining layout** before
  the daemon replies, without waiting for it to settle. If removing the last
  session stopped tmux, the empty layout belongs to the boot that was running
  before the removal.
- **Background captures never save an empty layout**, so a restarted server
  with no session cannot replace what a restore would bring back.
- **Other layout changes are saved once they stand still for `layoutSettle` (3 s).** A
  shutdown ends sessions and agents one by one, and the daemon may see those
  changes before the server is gone; they are not saved over the layout a
  restore should bring back. A layout equal to the last saved is not saved
  again.
- **A new boot id pins the layout.** When the multiplexer's boot id differs
  from the saved layout's, the saved layout moves to the `previous` slot
  and nothing is current until the new run saves its layout. Saves go on beside
  the pin and never touch it. A second boot change replaces the pin with the
  layout the daemon saved of the run between, so a person who skips restore
  and builds a new layout loses the first pin at the next boot change.

`restore.Snapshots` is the interface over the layouts (`Save`, `Current`,
`Pin`, `Previous`, `Discard`); the database keeps them as the `current` and
`previous` rows of its `layouts` table (`store/sqlite`), each saved in a
transaction with its boot id and time. A layout that cannot be decoded, or is
from a newer muxsy, is refused with an error naming its slot and left as it is.

## Restoring

The receiving daemon checks caller provenance before routing a restore or
discard, including a dry run. A tracked agent, a daemon-run command or an
agent named by a paired peer cannot make that decision. MCP offers neither
operation. People can still use the CLI and paired browser.

`restore.run` (`muxsy restore`) runs on the host it names. It and
`restore.discard` first run
`keepLayout`, since a restart the next refresh has not seen yet has not pinned
its layout; with hooks gone with the old server, that look may be up to a poll
interval away.

```text
restore.Deps.Run
  needs the Sessions and Splitter groups, else ErrUnsupported
  Snapshots.Previous                      none: ErrNoSnapshot (api code 1022)
  for each saved session
    a live session has its name           -> skipped
    its layout is damaged                 -> failed
    for each window, plan its panes       -> exact conversations or shells
      dry run                             -> report only
      otherwise                           -> build the window before planning the next
```

**Layout only.** `layout_only` bypasses program and conversation planning entirely. The same builder restores directories, splits, focus and session settings; its launch list is empty. Both modes skip live sessions and support dry runs.

**Plan.** `init.lua`'s `restore.programs` is the allowlist
([config.md](config.md)). A pane with a tracked agent follows the rule for its
agent kind alone: unlisted, it is a shell; listed (`true`), it resumes, unless
its conversation cannot be resumed (no provider ID or available session file,
conflicting transcript records, an already running or claimed conversation, or a daemon that starts no agents),
which leaves a shell and a `fallback` saying why. Any other pane whose program
name is listed gets its command typed into its shell. Everything else is a
shell in the saved directory, or in the home directory when that directory is
gone.

Each conversation can be started once per restore. A launcher veto before pane creation releases its claims for later windows. A failed session releases its claims only once the builder confirms it was never created or successfully removes it; an uncertain outcome keeps them reserved.

**Build.** A session is made window by window, and each window's panes by
splitting: the first pane is the session's (or `Spawn`ed for a later window), and each
split pane is the first pane of the second part of a split, so every pane is
made once, with its directory and, for an agent, its command. The agents of a
window start through `worktrees.Launcher.Start`, the same call a worktree's
agent uses: it runs the `spawn.creating` hooks, reserves each agent's id and
tracks each in its pane, and the window's panes are made inside its callback so
each agent's command is there when its pane is. `Spawner.launch` rewrites the
agent's command through its `agents.Resumer` before the tuning and MCP
arguments. A veto, or a command that cannot resume, before any pane is made
leaves the window's agents as shells with a `fallback` each. Typed commands go
in once the session is built, then each window's saved active pane is selected,
the active window's last. The session's category and removal block go back
through `Server.settleSession`, which gives the new session its short id.

A session that fails partway is killed, so a second restore makes it whole;
one failed session never stops the rest. The result is a `restore.Report`,
which `wireRestoreReport` turns into the API's `RestoreReport`.

A restored session is made by the multiplexer's own calls: the `session.creating`
and `session.created` hooks do not run for it, and it is not linked to a
worktree's record (a [future feature](../future-features.md)).

A dry run plans and reports the same lists, makes nothing and starts no agent.
Two restores never run at once (`Server.restoring`).

## Where it lives

| Piece | Package |
| --- | --- |
| saved types, `Capture`, `Saver`, `Snapshots`/`File`, `Deps.Run`, the `restore` setting | `internal/restore` |
| `keepLayout`, `restoreRun`, `restoreDiscard`, `settleSession`, the `Deps` that wire them | `internal/daemon/restore.go`, `methods.go`, `wire.go` |
| the topology and its layout | `internal/mux`, read by `internal/mux/tmux` |
| `agents.Resumer` and `Conversation`; each agent's resume | `internal/agents`, `claude`, `codex`, `pi` |
| `AgentStart.Resume` | `internal/worktrees`, `internal/spawn` |
| `muxsy restore` | `internal/ui/cli/restore.go` |

tmux fields are read between unit and record separators (`\x1f`, `\x1e`), and
the text fields (session and window names, program, directory) have those two
bytes and the backslash escaped by tmux's own `s` format modifier and
unescaped by the adapter, so no byte a directory can hold shifts another
field.

Resume per agent: Claude `--resume ID`, Codex `resume ID` (a subcommand, whose
own options take the tuning and MCP overrides that follow), Pi `--session` on
its session file, else its id.

## Tests

- `restore`: the tree (`tree_test.go`), the snapshot files, the saver's rules,
  capture, the plan and the setting, as unit tests of pure logic.
- `e2e/restore`: a real tmux server killed and restarted under a real daemon:
  layout, directories and an allowlisted program come back; a second restore
  skips; `--dry-run` changes nothing; `--discard` removes the pin; the empty
  new server does not overwrite the pin; each fake agent resumes on its
  conversation, and an unlisted agent does not start.
