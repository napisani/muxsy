# Agents reach muxsy through a stdio MCP server

`muxsy agent mcp` is an MCP server on stdio. Each tool call is one call to the
local daemon over the unix socket, so it needs no token. The daemon works out
which agent is calling from the process tree, not from anything the call says,
so an agent cannot pass for a person or for another agent. An agent muxsy
spawns gets the server for that run where its program takes one by argument
(`agents.MCPServer`: Claude `--mcp-config`, Codex `-c mcp_servers…`). Agents you
start by hand need it registered in their own config; dotfiles-nix registers it
for Claude Code, Codex and Pi.

The server teaches the agent how to use it. Its MCP instructions, sent when the
agent connects, cover the workflow: handing off a task, replying to a message,
worktrees, automations. Each tool describes its own parameters, states and
outcomes. The CLI exposes the same operations for shells, and the envelope on
an agent's message tells the receiver how to answer either way.

stdio works in every MCP-capable agent and needs no auth. An HTTP `/mcp` on the
daemon's listener, for agents outside the machine, is left for when one needs it.

Rejected:
- A separate agent skill beside the server: a second copy of the same guidance
  to install and keep in step, which only some harnesses load.
