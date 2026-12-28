# Sessions

A **Session** is a session of one Host's multiplexer, tmux, Rex, Zellij or
WezTerm (a workspace), addressed
by the short id its host's daemon minted (`s4`), by its name, or either after
`host/` for another host's (`supermicro/web`). The daemon keeps what the
multiplexer does not: the short id and the session's settings.

## Lifecycle

```mermaid
stateDiagram-v2
  [*] --> Creating: session.create
  Creating --> [*]: a session.creating hook vetoes
  Creating --> Live: made; session.created hooks
  [*] --> Live: agent.spawn or worktree.create (their own spawn.* and worktree.* hooks)
  Live --> Live: renamed, windows change, settings change
  Live --> Removing: session.remove (picker x, muxsy session kill, MCP kill)
  Removing --> Live: blocked, or a session.removing hook vetoes
  Removing --> [*]: killed; session.removed hooks
  Live --> [*]: killed outside muxsy
```

**Removal**, in order:

1. Refuse a session whose `remove-blocked` setting is set, with that text as
   the reason.
2. Move the client that asked away from the session first.
3. Run the `session.removing` hooks; any may veto.
4. Check `remove-blocked` again, since a block can be set during the hooks.
   From this check to the kill, setting `remove-blocked` waits.
5. Park other hosts' clients showing the session on the landing session.
6. Kill the session.
7. Release the worktrees it leaves unused (see [worktrees.md](worktrees.md)).
8. Run the `session.removed` hooks and check the session is gone.

## Settings

| Setting | Meaning | Changed by |
| --- | --- | --- |
| category | a reference to one of init.lua’s `categories`; empty follows the first | picker, web, `session set`, `session_set`, a worktree profile’s `category` |
| alert | a short note shown on the session's row | `session set`, `muxsy.alert`; cleared when a client switches to it |
| remove-blocked | a reason the session may not be removed | `session set`; an empty value clears it |

Removing a definition never changes a stored assignment. A nonempty name
that no longer matches, ignoring case, appears in Uncategorized. The view
has no persisted membership and is not a destination. Reinstating the name
resolves the reference again, including after layout restore.

Project, branch and pull request are looked up (enrichment) and cached with
the session's settings.

## Being listed

- A session whose name starts with `_muxsy_` is the daemon's own (host
  windows, landing) and is never listed.
- A `session.listing` hook may hide a session from lists. It still appears in
  `muxsy session list --all`.
- Another host's rows are **live** over a live link and **stale** while it is
  down. Before the link first syncs there are no rows, and the host's state
  reads **stored**.

## Saved layout and restore

The daemon saves every listed session's layout as the multiplexer changes: its
windows, split panes, directories, the program in each pane and the agent
tracked there ([restore.md](../architecture/restore.md)). When the multiplexer
restarts, the layout of the run before is pinned, and `muxsy restore` brings
it back:

```mermaid
stateDiagram-v2
  [*] --> Saved: the layout changes and stands still 3 s
  Saved --> Saved: it settles again or a removal checkpoints it
  Saved --> Pinned: the multiplexer restarts (new boot id)
  Pinned --> Live: restore.run makes the session
  Pinned --> Pinned: restore.run skips a name that is live, or a session fails
  Pinned --> [*]: restore --discard, or a later restart pins another
```

A restored session is a new session: it gets a new short id, and its category
and removal block are copied from the saved one. It is made by the
multiplexer's own calls, so the `session.creating` and `session.created` hooks
do not run for it; an agent it starts runs the `spawn.creating` and
`spawn.created` hooks as any spawned agent does.

## Invariants

- A short id is never reused on a host. It is tied to tmux's session id and
  creation time, so a later session that reuses tmux's id gets a new short id;
  Rex never reuses a session id. Zellij and WezTerm are the exception: a
  session's id is its name, with no creation time, so a session made again
  under a removed one's name takes its short id and settings.
- A session's daemon is the only one that creates, changes or removes it;
  other hosts forward the call.
- Removal never leaves the asking client on a dead session, and never kills a
  session whose removal is vetoed or blocked: a block set during a removal
  either stops it or comes after the kill.
- A name that is ambiguous, or that changed since the caller saw it, is
  refused with its own error rather than guessed.
- A restore never touches a live session: a saved session whose name is live
  is skipped, so a second restore skips what the first made.
- A successful explicit removal checkpoints the remaining layout, even when
  it left no sessions. Background captures never save an empty layout, and
  ordinary saves cannot overwrite the pin from the previous boot.
- Only what `restore.programs` lists starts again after a restore, agents
  included; every other pane is a shell in its saved directory.
