# A daemon passes on its peers' terminals

One page lists every linked host's sessions and agents, but streamed only its
own host's panes ([ADR 0030](0030-a-browser-streams-its-own-hosts-panes-live.md)).
Typing into a pane elsewhere meant opening that host's page: another address,
another pairing and another tab for each host. A phone, or an app that shows one
page, has no good way to do that.

A browser's `terminal` request may name a linked host (4.3). The daemon it paired
with opens the same stream on that host and copies messages both ways. Each
terminal has a WebSocket of its own through the ssh tunnel the link already
holds, so there is no byte channel to add to the link and no flow control to
write: a copy waits for the browser, and the owning daemon drops what a slow
reader falls behind on and draws the screen again, as it does for its own.

The owning host still checks that the pane is its own, sizes it, draws it and
audits it, under the name of the host that asked. The daemon in between audits
which browser it was. It limits each browser to sixteen terminals across all hosts;
a peer gets more, since it carries all of its browsers'.

This lets a peer's credential open a terminal, which only a browser's could. A
peer could already spawn and answer agents there, and linking takes an ssh login
to the host, which is full control of it
([ADR 0005](0005-a-pairing-grants-full-control.md)). A pairing with one host now
reaches the terminals of every host it links to, so revoke a lost phone on the
host it paired with. A host that accepts peers streams to them even with browser
access off.

Relaying stays one hop: a peer that names a third host is refused. A host says in
its link state whether it streams, because a daemon before 4.3 would ignore the
host and open its own pane of the same id.

Rejected:
- The page pairing with every daemon and merging their lists: it repeats the
  relay's work in the browser, loosens the page's same-origin policy and still
  needs a pairing per host.
- A page that switches between hosts, pairing by itself: fewer steps, but still
  separate inboxes.
- Output over the link's own connection: one slow terminal would hold up the
  peer's calls and events.
