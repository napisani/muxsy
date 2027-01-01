# Muxsy agent skills

| Skill | Use it to |
| --- | --- |
| [`muxsy-build-tui`](muxsy-build-tui/SKILL.md) | Build a standalone terminal client for the Muxsy daemon. |
| [`muxsy-build-web-ui`](muxsy-build-web-ui/SKILL.md) | Build and mount a custom browser client. |
| [`muxsy-manage-config`](muxsy-manage-config/SKILL.md) | Author runtime or config automations, or edit a host's `init.lua` or a repo's `.muxsy.lua`. |
| [`muxsy-review-automation`](muxsy-review-automation/SKILL.md) | Diagnose a run and propose one correction without changing the job. |
| [`muxsy-walkthrough`](muxsy-walkthrough/SKILL.md) | Walk a person through a change set in the Guide and Annotated diff views. |

The automation skills are optional. Copy either directory into the same
skills locations below. The daemon and MCP tools provide the evidence and
editing controls even when neither skill is installed.

To install a builder skill, copy its directory into `.agents/skills/` for
Pi or Codex, or `.claude/skills/` for Claude Code, in the consumer project.
The two builder skills can be copied independently and are available to
load on Muxsy client-building requests. Give the agent the path to a Muxsy
checkout or source module that matches the target daemon so it can read the
examples and API contract.

Example requests:

- "Build a Muxsy picker that previews sessions outside tmux and switches
  when run inside it."
- "Build a static Muxsy session board at `/ui/ops/`. Keep it connected across
  daemon restarts and read its title from Lua."

`muxsy-walkthrough` needs only an installed Muxsy, not its source. Copy its
directory in the same way, into the project or your home directory. It is
optional: **Ask for walkthrough** in the web client sends the agent the format.

The [client quickstart](../docs/client-quickstart.md) has the runnable examples.
