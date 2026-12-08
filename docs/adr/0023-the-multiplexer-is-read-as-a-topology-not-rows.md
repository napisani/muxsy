# The multiplexer is read as a topology, not as rows

`Backend.Snapshot` returns a `mux.Topology`: the server's sessions, each with
its windows, each with its panes and the layout that places them. It no longer
returns `mux.Row`, a flat record of one pane with its window's and session's
facts beside it. The rows were `tmux list-panes -a` carried across the seam as
it came; every consumer then grouped them back into sessions and windows
(`snapshot`, `restore.Capture`, `lifecycle`, `spawn`), and the daemon wrote its
own settings into them (`Row.Values`) for `snapshot` to read out again.

The model is the tree the domain already works in:

- **Session** is muxsy's name for a multiplexer's top-level named group of
  windows. It is required: a multiplexer with no such group, as kitty has none,
  presents one implicit session, and WezTerm's workspace is one. Everything
  built on sessions (short ids, switching, removal, categories) stays.
- **Window** is the unit a session shows, which most multiplexers call a tab.
  The word stays, in the code and in the API.
- **Pane** holds its identity, whether it is active or dead, its directory and
  the name of its foreground program. Anything that changes while a person
  watches, such as the screen, stays in the methods that read it.
- **Layout** is a window's split tree over its panes' ids. A multiplexer with
  a native tree supplies it; one that reports only pane rectangles supplies
  those, and `mux` derives the tree from them with the code `restore` used for
  that (`BuildTree`, moved down). Panes no tree explains are an even row.

The multiplexer keeps no muxsy setting. Category, alert, project, pull request
and short id live in the daemon's store, keyed by a session's identity (its
instance, id and creation epoch), and `snapshot` takes the topology and a
lookup of them. `mux.Key` and `Row.Values` go.

The API follows the model rather than hiding it, so the protocol's minor
version rises: a pane carries its directory and program, and a window its size
and layout, to clients, and a peer's text in them is made printable like the
rest of its rows. The store keeps its shape: a session's identity there, its
instance, id and creation epoch, is what the topology already holds, so no
migration is made.

Rejected:
- Keeping rows as the transport and grouping them once in `mux`: the tmux
  adapter would still shape what every other multiplexer returns.
- A session-less model: every consumer of sessions would handle a server
  that has none, for a multiplexer muxsy does not yet support.
- Rectangles only, or a tree only: either throws away what a multiplexer with
  the other form already knows, or makes every adapter derive it.
- Renaming Window to Tab: a break of the API and every client for a word.
