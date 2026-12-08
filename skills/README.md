# Muxsy agent skills

| Skill | Use it to |
| --- | --- |
| [`muxsy-build-tui`](muxsy-build-tui/SKILL.md) | Build a standalone terminal client for the Muxsy daemon. |
| [`muxsy-build-web-ui`](muxsy-build-web-ui/SKILL.md) | Build and mount a custom browser client. |
| [`muxsy-manage-config`](muxsy-manage-config/SKILL.md) | Edit a host's `init.lua` or a repo's `.muxsy.lua`. |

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

The [client quickstart](../docs/client-quickstart.md) has the runnable examples.
