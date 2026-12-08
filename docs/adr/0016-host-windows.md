# Another host's session opens in a local window onto that host

To show you a session on another host, muxsy keeps one hidden local tmux
session per remote host and local client (`_muxsy_to_<host>_<client>`). Each
holds one ssh or mosh attach to that host's tmux. Picking a session there asks
that host's daemon to move its client to the session, then switches your client
to the window. A second session on the same host reuses the connection.

The remote client registers its pid with its daemon, which is how that daemon
finds and moves it. Before a session it shows is killed, the daemon parks the
client on a `_muxsy_landing` session, which it also shows after a session dies.
Windows of clients that left, or of hosts no longer linked, are closed.

One connection per host, however many sessions you visit; with mosh, one window
survives laptop sleep for all of a host's sessions. The cost is a two-step
switch whose remote half can fail, and nested tmux's usual friction, which the
window's own key table handles.

Rejected:
- One hidden window per remote session visited.
- Streaming terminals through the daemons' API, for a terminal that can
  attach; a browser, which cannot, streams its own host's panes (ADR 0030).
