---
name: muxsy-manage-config
description: Author or correct a Muxsy automation from a request or session using MCP or init.lua. Read, change and check host init.lua and repo .muxsy.lua.
disable-model-invocation: true
---

# Manage muxsy's configuration

For an automation, start with [authoring](references/automations.md#author-a-job).
An ad hoc job uses the daemon, not a file. Follow the file workflow below
only for a config job or another config setting.

muxsy has two config files, both Lua 5.1 that the daemon runs:

- **init.lua** is personal and global: hooks on muxsy's events, and settings
  such as `hosts`, `agents`, `repos`, `categories` and `automations`. One file
  is shared by every host, so anything host-specific names its host.
- **.muxsy.lua** belongs to one repo: how its worktrees are made, set up, laid
  out, merged and removed. It returns a table of data.

The daemon reloads init.lua on its own a few seconds after a save. It reads a
repo's .muxsy.lua only once the user has trusted that exact content.

## Steps

1. **Find the real file.**
   - init.lua: `$MUXSY_CONFIG`, else `$XDG_CONFIG_HOME/muxsy/init.lua`
     (`~/.config/muxsy/init.lua`). It is often a symlink into a dotfiles repo:
     resolve it (`readlink -f`) and edit the target there, so the change is
     kept and committed with the rest of the dotfiles.
   - .muxsy.lua: at the root of the repo's **main checkout**, never in one of
     its worktrees (`<repo>__worktrees/...`), which muxsy does not read.

   Done when you hold the resolved path you will edit, and have read the whole
   current file.

2. **Learn the installed shape.** Run `muxsy config types`: a LuaLS definition
   file generated from the installed muxsy, naming every event and its `ev`
   fields, every setting and its type, every `.muxsy.lua` key
   (`muxsy.repoconfig.File`) and every automation function. It beats any
   description, this one included, when they differ. `muxsy doctor` says
   whether the daemon runs this same build; if not, the daemon reads the file
   with its own, older shape (see Version skew below).

   Done when you know the exact keys and types for what you will change, for
   the version that will read it.

3. **Read the reference for your change.**
   - Hooks, events, `ev` fields, `run_command`, or a setting:
     [`references/init-lua.md`](references/init-lua.md).
   - An automation (`automations = {...}`):
     [`references/automations.md`](references/automations.md).
   - A repo's `.muxsy.lua`: [`references/repo-file.md`](references/repo-file.md).
   - A worktree session's windows and panes (`prepare_layout`, in either
     file): [`references/layout.md`](references/layout.md).

4. **Edit**, holding to the rules below.

5. **Verify** that the daemon read it as you meant.
   - init.lua: wait a few seconds, then run `muxsy doctor`. Its `config
     init.lua` line says `loaded`, or gives the load error with its line
     (`init.lua:12: ...`). Without `muxsy doctor` (an older build), read the
     newest `config.reload` line of `daemon.log`, in `~/Library/Caches/muxsy`
     or `~/.cache/muxsy`: an `err` there is the load error. A setting's effect shows where it acts: `muxsy repo list` for `repos`,
     `muxsy agent models KIND` and a spawn for `agents`, `muxsy automation
     list` for `automations`.
   - .muxsy.lua: run `muxsy repo status DIR`. The edit makes the file
     untrusted, and muxsy refuses worktrees of an untrusted repo. Trusting is
     the user's decision: show them the change and ask them to run `muxsy repo
     trust DIR`, which shows the file, or what changed since they last trusted
     it, and asks. Run it with `--yes` only when they say so.

   Done when doctor says `loaded` (or `repo status` shows the file trusted) and
   the setting you changed shows its new value where it acts.

## Rules

- **Strict loading.** Every setting is checked when init.lua loads. A wrong
  type, a missing required key, an unknown key (a typo such as `atach`), an
  unknown event or a bad hook option stops the whole load, with the line. The
  daemon then keeps running the last version that loaded, until it restarts:
  after a restart a broken file means no config at all. Verify every edit.
- **Version skew.** A key or setting newer than the running daemon is an
  unknown key to it. When init.lua is a symlink into a working tree, a save is
  live at once, before the newer muxsy is installed. Write only what the
  daemon's build knows (`muxsy config types` from that same build), and
  upgrade muxsy on every host before using what a newer build adds.
- **One file, every host.** init.lua is shared. `~` in a path is the home of
  the host reading it, and an automation must name its `host`. Write
  host-specific logic as a check of `ev.host` in a hook.
- **A small Lua.** Lua 5.1 with the base, `string`, `table` and `math`
  libraries only: no `os`, `io`, `require`, `dofile` or `load`. A hook reaches
  the machine only through `run_command`. `.muxsy.lua` has not even that: it
  computes a table.
- **No secrets.** init.lua usually lives in dotfiles, and `run_command`'s
  argv is logged. A secret comes from a command that fetches it when it runs.
- **Hooks answer.** An `...ing` hook returns `false, "reason"` to veto, and
  nothing to let the moment go on. A hook that errors only warns, unless its
  options say `on_error = "cancel"`.
