# Nothing has left until two reads lack it

The daemon forgets a session's short id, category, labels and widgets, and
drops its agents, once the session is gone. It learned that from a session
being absent from one read of the multiplexer. A busy tmux can leave a pane out
of one answer and not say so, and a short answer then deleted what a person had
set and reported a running agent as exited.

`snapshot.Watcher` now decides what has left, for everything that forgets. A
look that lacks something the daemon keeps reads again at once, and only what
both reads lack has left. A failed second read settles nothing, and a look never
judges what is newer than itself. Reading the list anywhere else forgets
nothing.

The second read costs one multiplexer call, only when something is missing, so
a closed session still goes from the list in the refresh that noticed.

Rejected:
- Waiting for the next refresh to confirm: a closed session would stay listed
  for up to the poll interval.
- Trusting each multiplexer to detect its own short answers: tmux's parser does,
  and missed a case. The cost of the next miss is a person's settings.
