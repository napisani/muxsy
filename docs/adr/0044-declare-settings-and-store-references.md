# Declare settings in Lua and store references in app state

A user should be able to reproduce their setup on another host by taking
their configuration, not a copy of a running daemon's database. Put portable
definitions, defaults and policy in `init.lua`. Keep operational facts such
as assignments, remembered selections, pauses and run history in app state.
Do not infer a missing definition from those facts or maintain a writable
copy of the user's settings.

A reference can outlive its definition. Preserve it and define safe behavior
for the unresolved case. An empty category means the default; a nonempty
unknown name puts a session in Uncategorized until the name returns or
someone moves the session. The fallback is a view, never a value to save.
For something that executes code, a missing definition must not authorize
execution. Existing runtime automations have their own explicit lifecycle
([ADR 0018](0018-anyone-may-add-an-automation.md)); this decision does not
migrate them.

A person or agent edits the actual Lua source. Muxsy provides discovery,
validation, live reload and diagnostics. It never rewrites an executable
file that can contain helpers, host conditions and comments. This costs
clients a general-purpose settings editor, but avoids merge precedence,
lost edits and a second format to version.

Design the CLI for people and MCP for agents. An agent with a file editor
should not need a shell command to complete an agent-permitted Muxsy
workflow. Describe the sequence and recovery in MCP instructions. Keep
human decisions and terminal/bootstrap operations explicit in the
[parity table](../../cmd/muxsy/parity_test.go), not as silent gaps.
