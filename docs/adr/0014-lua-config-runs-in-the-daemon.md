# init.lua runs in the daemon, in sandboxed gopher-lua

All of the user's Lua runs in the daemon, which reloads `init.lua` when it
changes. A file that fails to load keeps the last good config and shows the
error in every client. The picker has no Lua, so a view rule such as hiding a
session is a hook on the `session.listing` event, run where the session lives.

The engine knows no event or setting by name. Each is declared by the package
that owns it (`hook.NewEvent`, `hook.NewSetting`, `hook.NewCallback`) and listed
in `cmd/muxsy/config.go`, so adding one touches only its owner and the list.
`muxsy config types` generates editor definitions from the same declarations.

gopher-lua is a VM, not a sandbox. `internal/luavm` opens only the base,
string, table and math libraries, removes the base functions that load code or
print around the log, and bounds every call with a deadline the VM checks on
every instruction. A VM is not safe for concurrent use, so the engine keeps a
pool of states that each evaluated the same file. A repo's `.muxsy.lua` and
runtime automation programs use the same sandbox, each in a state of its own.

Rejected:
- Splitting Lua between the daemon and the picker.
- Applying config changes only on restart.
