# Layouts are saved in their own file, and the last boot's is pinned

The storage is superseded by [ADR 0024](0024-state-lives-in-sqlite-behind-repositories.md): the two layouts are the `current` and `previous` rows of the `layouts` table. The rest stands.

The daemon saves each host's sessions as they change: for each session its
name, category and removal block, and for each window its panes as a tree of
splits with percent sizes and the size of each window, each pane with its directory, the name of its
program and the agent muxsy tracks in it. The tree is muxsy's own, built from
the geometry every multiplexer reports, and holds no multiplexer id, so any
Backend with sessions, splitting and a boot id can save and restore it.

The snapshot is `snapshot.json` in the state directory, beside `state.json`
and written the same way, behind the small `restore.Snapshots` interface.
Layout changes far more often than the store's ids, trust and pairings, and a
damaged snapshot must not stop the store from opening. A later SQLite store
(see `future-features.md`) implements the interface as a table.

A restarted server is empty, and saving it would erase what you want back. So
a snapshot with no session is never saved (the daemon's own `_muxsy_` sessions
do not count, a session a hook hides from lists does), and when the multiplexer's
boot id changes the daemon pins the last snapshot as `snapshot.previous.json`.
A shutdown ends sessions and agents one by one, and the daemon may see that
before the server is gone, so a changed layout is saved only once it has stood
still for a few seconds.
Saves go on beside it and never touch it. `muxsy restore` reads the pinned
file, and `muxsy restore --discard` removes it. A person who skips restore and
then builds a new layout loses the pin at the next boot change; the report
says which snapshot it used and when it was taken.

Rejected:
- A section of `state.json`: every layout change rewrites everything else, and
  one bad section refuses the whole store.
- A rolling history of the last few snapshots: the old layout ages out as the
  new server is used, and a person must pick which to restore.
- Saving the multiplexer's own layout strings: exact on tmux, but an opaque
  blob per backend, and a second multiplexer would need its own.
- Pane ids in the snapshot: they do not survive a server restart.
