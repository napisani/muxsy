# prepare_layout: a worktree session's windows and panes

`prepare_layout` answers how the session of a new or reopened worktree is laid
out. init.lua's sets the default for every repo; a repo's `.muxsy.lua`
overrides it. Without either, the session is one pane for the agent, where
setup runs first.

It is a layout table, or a function of `ev` returning one. A function that
returns `nil` passes: a repo's falls back to init.lua's answer, and init.lua's
to the built-in layout.

```lua
-- init.lua: an editor with setup beside the agent
prepare_layout = function(ev)
  return { panes = {
    { command = "nvim", focus = true, setup = true },
    { agent = true, split = "horizontal", size = 40 },
  } }
end
```

```lua
-- .muxsy.lua: init.lua's layout, plus a window for the dev server
prepare_layout = function(ev)
  local layout = ev.default or { panes = { { agent = true } } }
  if ev.profile == "review" then return layout end
  local windows = layout.windows or { { name = "work", panes = layout.panes } }
  table.insert(windows, { name = "server", panes = { { command = "pnpm dev" } } })
  return { windows = windows }
end
```

## `ev`

| Field | Holds |
|---|---|
| `host` | the host the worktree is on |
| `repo` | `{ name, root }`, root being the main checkout's path |
| `worktree` | `{ name, path, line?, base? }` |
| `profile` | the profile's name, or nil |
| `agent` | `{ kind, prompt }` when an agent was asked for (`prompt` is whether it has a first prompt), else nil |
| `reason` | `"create"` for a new worktree, `"open"` for reopening one |
| `default` | in `.muxsy.lua` only: init.lua's answer for this `ev`, or nil |

## The layout table

Exactly one of `panes` (one window) or `windows = { { name = "...", panes =
{...} }, ... }`. A window holds 1 to 8 panes.

Each pane is one of three things:

- `command = "..."`: runs in the user's interactive login shell, as if typed,
  so their aliases and functions work; the shell stays when the command ends.
- `agent = true`: the requested agent. `agent = "claude"` (a kind) starts that
  agent when none was requested.
- neither: a login shell.

| Pane key | Meaning |
|---|---|
| `split` | `"horizontal"` (side by side) or `"vertical"` (stacked). Required on every pane after a window's first, and not allowed on the first |
| `target` | which earlier pane of the window to split, counted from 1; default the pane just before |
| `size` | percent of the split pane this one takes, 1 to 99 |
| `focus` | select this pane; at most one pane in the layout has `focus` or `zoom` |
| `zoom` | select and zoom this pane |
| `setup` | setup runs here; at most one pane |
| `dir` | start in this directory, relative to the worktree, inside it |
| `env` | variables added to this pane, beside the profile's `env` and the `MUXSY_*` variables |

A pane cannot set both `agent` and `command`.

## When a layout breaks the rules

A layout that breaks a rule, or a function that errors, is a warning, and
the next one is used: the repo's, then init.lua's, then the built-in. A layout
without an agent pane still gets the requested agent beside its last pane.
Setup goes to the `setup` pane, else the first pane that is not an agent's,
else a window of its own.

To check a layout, create a throwaway worktree (`muxsy worktree create
try-layout`), look at the session and any warning the command prints, then
`muxsy worktree remove try-layout --delete-line`.
