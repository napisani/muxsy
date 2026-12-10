# CLI help contract

Every command path, including groups, foreground `daemon`, and `internal` helpers, must answer both `muxsy PATH --help` and `muxsy PATH -h`. Print to stdout, leave stderr empty, and exit 0 before logging, loading configuration, contacting a daemon, reading stdin, or starting another program. A literal `--help` in message text, an option value, or forwarded arguments is data, not a request for Muxsy help.

- Add the path to `help_pages.go` when changing dispatch in this package **or** `cmd/muxsy`. Use `help.go` to render it; don't build a separate help screen in the handler. Groups list every immediate child, including helpers.
- Give the actual invocation, a description, positional arguments (when applicable), options, and a concrete example. Name meaningful defaults, mutually exclusive choices, stdin conventions, and side effects. For scripting commands, explain nonstandard exit codes.
- Register options once on the `FlagSet` passed to the command binder. Help inspects those same definitions and defaults. Keep the few fixed-argv commands' options in `helpFlags` in sync with their parsers.
- Run `go test ./cmd/muxsy ./internal/ui/cli` from the Muxsy root. For a dispatch change, also exercise the built binary with no daemon: navigate from the parent's help to the leaf and verify that asking for help cannot run the operation.
