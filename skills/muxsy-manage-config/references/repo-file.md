# A repo's .muxsy.lua

`.muxsy.lua` sits at the root of the repo's main checkout and returns one
table, which says how muxsy makes, sets up, lays out, merges and removes the
repo's worktrees. Commit it to share it, or keep it local (ignored). A repo
without one takes every default.

```lua
---@type muxsy.repoconfig.File
return {
  name = "app",
  worktree = {
    base = "master",
    dir = "{repo}__worktrees/{name}",
    on_remove_line = "delete_merged",
  },
  files = { copy = { ".env" }, symlink = { "node_modules" } },
  setup = { commands = { "pnpm install", "scripts/db create" } },
  teardown = { commands = { "scripts/db drop" } },
  merge = { strategy = "squash", into = "base", commands = { "make check" }, remove_after = true },
  profiles = {
    review = { setup = false, files = false, teardown = false, category = "Reviews", env = { REVIEW = "1" } },
  },
  prepare_layout = function(ev) ... end,   -- see layout.md
}
```

## What the file can do

It runs in a Lua state of its own with the base, `string`, `table` and `math`
libraries only: no `on`, no `run_command`, no `print`, no files. It computes
its table and nothing else. Everything but `prepare_layout` is data, and an
unknown key or a wrong type makes the whole file invalid (`muxsy repo status`
says why).

## Trust

muxsy reads the file only once the user has trusted its exact content. Any
change, yours included, makes it untrusted again, and `muxsy worktree create`
then refuses the repo. After editing, show the user the change and ask them
to run `muxsy repo trust DIR`, which shows the file, or the diff since they
last trusted it, and records its hash once they agree. Pass `--yes` only when
the user says to. `muxsy repo status DIR` shows `absent`, `untrusted`,
`invalid` (with the problem) or `trusted`, and what it sets.

## Keys

Every key is optional.

| Key | Meaning | Default |
|---|---|---|
| `name` | the repo's name in listings and the create form | the main checkout's directory name |
| `worktree.base` | what a new line starts from: `"current"` (the main checkout's line), `"auto"` (the repo's default line) or a revision such as `"master"` | `"current"` |
| `worktree.dir` | where a worktree goes: `{repo}` is the main checkout's path, `{repo_name}` its directory name, `{name}` the worktree's (its line, `/` as `-`) | `"{repo}__worktrees/{name}"` |
| `worktree.on_remove_line` | what removing a worktree does to its line: `"keep"`, `"delete_merged"` or `"delete"` | `"keep"` |
| `files.copy`, `files.symlink` | paths, relative to the repo, copied or linked from the main checkout into each new worktree: ignored files a fresh checkout lacks, such as `.env` or `node_modules`. A path may not leave the repo | none |
| `setup.commands` | shell commands run in order in the new worktree's setup pane | none |
| `teardown.commands` | shell commands run before a worktree is discarded | none |
| `merge.strategy` | `"merge"`, `"rebase"` (onto the target, then fast-forward) or `"squash"` | `"merge"` |
| `merge.into` | `"base"`, the line the worktree started from, or a line name | `"base"` |
| `merge.commands` | checks run in the worktree before merging; one failing stops the merge | none |
| `merge.remove_after` | remove the worktree and its merged line after a merge | `true` |
| `profiles` | name → profile, chosen with `--profile NAME` or in the create form | none |
| `prepare_layout` | the worktree session's windows and panes, a table or a function; overrides init.lua's. See `layout.md` | init.lua's |

### Profiles

A profile varies one worktree, such as a review checkout that skips setup:

| Key | Meaning | Default |
|---|---|---|
| `setup` | run `setup.commands` | `true` |
| `files` | copy and link `files` | `true` |
| `teardown` | run `teardown.commands` | `true` |
| `category` | the picker category the worktree's session is filed under | none |
| `env` | variables added to setup, teardown and every pane | none |

## How setup and teardown run

Both run in the user's own shell, in the worktree, with these set, plus the
profile's `env`:

| Variable | Value |
|---|---|
| `MUXSY_WORKTREE` | the worktree's path |
| `MUXSY_WORKTREE_NAME` | its name |
| `MUXSY_REPO` | the repo's name |
| `MUXSY_REPO_ROOT` | the main checkout's path |
| `MUXSY_LINE` | the worktree's line (branch) |
| `MUXSY_BASE` | the line it started from |

Setup runs in the setup pane, where the user watches it, with no time limit.
An agent pane waits for setup to finish, and the agent's first prompt waits
for the agent. A failed setup leaves the worktree `setup_failed` and the
agent's pane a shell; `muxsy worktree setup NAME [--files]` runs it again in
the user's terminal. A failing teardown keeps the worktree, with the reason.

Nothing from the repository runs while a worktree is made, its git hooks
included: only these commands, and only once the file is trusted. A pull
request from a fork runs no setup and copies no files until the user has read
it and runs `muxsy worktree setup --files NAME`.

## Writing good commands

- Each command is one shell line; make it idempotent, because a failed setup
  is run again from the start.
- Use the variables above rather than hardcoded paths, so the file works for
  every worktree and on every host.
- A command that needs a secret fetches it as it runs (a secrets CLI); never
  write the secret into the file.
- Keep slow, optional work out of `setup`, or put it behind a profile that
  turns setup off.
