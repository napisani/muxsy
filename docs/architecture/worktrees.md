# Repos and worktrees

Each host's daemon makes, sets up, merges and removes the worktrees of that
host's repos ([ADR 0015](../adr/0015-muxsy-owns-worktrees.md)). See the
[user guide](../user-guide.md#repos-and-worktrees) for commands, the
[configuration reference](../configuration.md#configure-a-repo) for
`.muxsy.lua`, and the [domain model](../domain/worktrees.md) for states and
invariants.

## Modules

| Package | Owns |
| --- | --- |
| `internal/worktrees` | the lifecycle: create, open, set up, merge, remove, adopt, prune; reconciling after a restart; the `repos` setting and the `worktree.*` events |
| `internal/repoconfig` | reading a repo's `.muxsy.lua`, only once trusted, into `repoconfig.Config` (worktree dir and base, files, setup, teardown, merge, profiles) and its `prepare_layout` callback |
| `internal/layout` | the layout a session is built from, as `prepare_layout` answers it, and its checks |
| `internal/vcs`, `internal/vcs/git` | source control in Repo, Worktree and Line terms; Git is the only implementation and the only code that runs `git` |
| `internal/forge`, `internal/forge/github` | review lookups for `--review` and enrichment; GitHub is the only implementation and the only code that runs `gh` |
| `internal/spawn` | starting an agent in a worktree's agent pane |
| `internal/lifecycle` | releasing worktrees a removed session leaves unused |

`worktrees.Manager` takes its dependencies in `worktrees.Deps`: VCS, store,
backend, hooks, settings, layouts, forge, agent starter, session names,
command runner and logger.

## Trust

`.muxsy.lua` is code the repo supplies. `repoconfig` hashes the file and
reads it only when `RepoTrust` in the store records that hash for that path.
`repo.status` shows the content, and what changed since it was last trusted.
`repo.trust` records the hash only while the file still hashes to what the
user was shown. The file runs in its own `luavm` state, with no `on`, no
`run_command` and no file access. An untrusted or changed file makes
`worktree.create` fail with code 1012.

## Creating

```mermaid
flowchart TB
  req["worktree.create / agent.spawn with a worktree"] --> lock["lock the repo"]
  lock --> name0["work out the line, base and path (a review is looked up here)"]
  name0 --> exists{"a worktree already at the path?"}
  exists -->|"muxsy's, or one to adopt"| reopen["open its session (open_if_exists)"]
  exists -->|no| hook{"worktree.creating hooks"}
  hook -->|"a hook supplies a path"| supplied["record as supplied, ready; muxsy never sets it up or removes it"]
  hook -->|"veto"| refused["refused"]
  hook -->|"go on"| record["record: made, creating"]
  record --> resolve["vcs: resolve the start (fetching as needed)"]
  resolve --> checkout["vcs: add the worktree; create the line if new"]
  checkout --> files["copy and symlink files (unless the profile says not)"]
  files --> created["worktree.created hooks"]
  created --> state{"setup commands?"}
  state -->|yes| settingup["setting_up"]
  state -->|no| ready["ready"]
  settingup & ready --> open["claim the session name, open the session from the layout"]
```

A failed checkout or file copy rolls everything back: the checkout, a line
muxsy created, and the record. So does an agent that cannot be started once
the session opens (an unknown kind, or a `spawn.creating` veto). A session that
will not open leaves a worktree being set up `setup_failed`, and a ready one
`ready`. `worktree.create` with `open_if_exists`
opens a worktree that exists instead of failing with code 1013, unless that
worktree is on another line than the one asked for: a name, given or made
alike from two lines (`feat/x`, `feat-x`), would otherwise reopen the wrong
checkout, so that is refused with 1013 naming both lines. A name left out is
`api.WorktreeName` of the line, which clients show before they ask.

`repo.open` resolves a source before looking for checkouts. An origin
branch is fetched rather than taken from the cached remote-tracking ref;
`origin/name` selects the remote even when that local name exists. A PR
checkout must be at the fetched head. When no checkout matches, a new one
is isolated from existing sessions.

### Opening and setting up

The session is built from the layout (`prepare_layout` from the repo's file,
given init.lua's answer as `ev.default`, else init.lua's, else one agent
pane). While the worktree is `setting_up`:

- **The setup pane** runs `muxsy internal worktree-setup <path> -- <its own
  command>`. That asks the daemon for the setup commands (`worktree.setup`),
  runs them in the user's shell with the `MUXSY_*` variables and the profile's
  `env`, reports the result (`worktree.setup_done`), then runs the pane's own
  command.
- **Agent panes** run `muxsy internal await-worktree <path> -- <agent>`,
  which polls until setup succeeds before the agent starts.
- **The agent's first prompt** is an ordinary send, so it waits for the agent.

A failed setup leaves the worktree `setup_failed`. Its agent panes say why, offer
a shell to fix it in, and start the agent once a setup succeeds: `muxsy worktree
setup` runs it again from any terminal, with `--files` to copy the files first.
Until then the agent's sends are held, and say that the setup failed. For a fork PR, the worktree record keeps which PR
needs review. It opens only a shell or an explicitly requested agent until
the user opts into setup, including when it is reopened after a restart.

### Retrying a failed agent

A launch records the worktree path and selected profile, not environment
values. If its pane supplied variables, the launch also records the layout
request (including whether a prompt was requested, never its text) and pane
position. Retry requires the same session on a ready worktree. It resolves
the profile and, when needed, calls the trusted layout selector again and
checks the program and directory at that position. It does not create panes,
provision files or run setup.

## Merging

`Manager.Merge` merges a worktree's line into its recorded base, or another
line, by merge, rebase or squash. A remote-tracking base is useful for diffs
but is not a local merge target, so the caller must name a local branch.

1. The worktree must be `ready` or `kept` and have no changes; muxsy never
   commits for the user.
2. `merge.commands` run in the worktree first.
3. The target is merged where it is checked out, or in a temporary worktree
   when it is checked out nowhere. muxsy never switches a checkout's line.
4. A conflict leaves the target where it was. A rebase's conflict is left in
   the source worktree, and the error lists the files (code 1015).
5. Unless `keep` or `merge.remove_after = false`, the worktree and its merged
   line are removed.

## Removing

`Manager.Remove` refuses a supplied worktree and a repo's main checkout, then:

1. keeps it (`kept`, with the reason, code 1014) when it has changes
   (uncommitted edits or untracked files), unless forced;
2. marks it `removing` and closes its sessions;
3. fires `worktree.removing` (a hook may keep it) and runs the teardown. A
   failing teardown keeps it;
4. moves the checkout aside (`Git.Remove`), checks the moved copy for changes
   unless forced and for sessions by either path (`stillFree`), and puts it
   back and keeps the worktree when either is found; else prunes it, deletes
   it in the background and applies the line policy: `on_remove_line` or the
   request's `line` (`keep`, `delete_merged`, `delete`);
5. drops the record and fires `worktree.removed`.

Removing the last session of a worktree muxsy made or adopted removes the
worktree the same way, in the background (`lifecycle` asks `worktrees`).
`worktree.adopt` takes over worktrees made elsewhere; `worktree.prune` with
`gone` removes those whose upstream line was deleted.

## Restarts

`Manager.Reconcile` runs once when the daemon starts:

| Left as | Becomes |
| --- | --- |
| `creating`, checkout on disk | `setup_failed` ("run `muxsy worktree setup --files`") |
| `creating`, nothing on disk | dropped |
| `setting_up`, no session left to run it | `setup_failed` |
| `merging` | `ready` |
| `removing`, no live session uses it | checkout removal resumes, but the line is kept |
| `removing`, a live session uses it or the daemon cannot tell | `kept` |

The stored `removing` state does not include the caller's line policy.
Recovery never infers permission to delete a line from the repo default.

## Concurrency

Operations on one repo take its lock, so a create, a merge and a removal of
the same repo never interleave. Session names are claimed through
`lifecycle.Names`, which `session.create` shares, so two creations never pick
the same name.
