# tmux, behind a multiplexer seam

tmux is muxsy's only multiplexer today, and the seam in `internal/mux` is there
for the ones to come. `mux.Backend` is the floor every multiplexer must provide:
snapshot, spawn, close, paste, submit, capture, view, preview and process.
Sessions, splitting, client switching, attaching, host windows, change events and
boot ids are optional groups, declared in `Caps` and reached through functions
such as `SessionsOf`, `SwitcherOf` and `EventsOf`, which return `ErrUnsupported`
when a backend lacks the group. `internal/mux/tmux`
is the only package that knows tmux's commands, formats and options.

The floor is what tmux, Zellij, WezTerm and kitty all document. Agent state and
settings are never stored in the multiplexer (ADR 0008), because Zellij has no
per-pane key-value store. Paste and submit are separate operations, and every
backend has an instance id so two servers on one host never collide.

A second multiplexer means a new package implementing `Backend`, probed version
by version; nothing outside `internal/mux` should need to change.
