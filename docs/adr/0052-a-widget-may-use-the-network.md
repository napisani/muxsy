# A widget may use the network

A Session widget's frame may load scripts, styles, fonts, images and media
from any `https:` origin, and call any `https:` or `wss:` one. It could reach
nothing before, so an agent had to inline a charting library to draw a chart,
and a widget could show no live data. Pi Roam's and bb's widgets have the
network, inside the same kind of sandbox.

The sandbox is unchanged, and it is what protects muxsy. The frame has an
opaque origin, so a script from anywhere reads no pairing, no storage and no
part of the page. Its policy names no `'self'` and no `http:`, so it cannot
call this daemon, which answers over plain HTTP
([ADR 0045](0045-noise-for-direct-network-connections.md)), nor a server on
the person's machine. The document still arrives by message, never from an
address of its own.

What we give up: a widget can send what it holds anywhere. That is its
`data`, its `state`, what a person types into it and the text of the messages
it sends. A script it loads from a compromised origin can do the same, and
can queue a message to the agent on a person's click
([ADR 0043](0043-a-click-in-a-widget-sends.md)). We accept that, as we accept
that an agent can already run any command its user can
([ADR 0013](0013-agents-have-the-users-rights.md)). Keep credentials out of a
widget's data and state.

`http:` stays refused. A page served over TLS later would block it as mixed
content, and it is how a widget would reach a dev server or a router on the
person's network.

Rejected:
- A list of origins each widget declares and a person approves, as MCP Apps
  has: a question for every widget, to protect data an agent could send
  through its shell anyway.
- Libraries served by the daemon instead of the network: no live data, and a
  list of libraries to choose and keep current.
- Letting a widget call the daemon through the page: more than Pi Roam or bb
  give a widget, and what a plugin is for.
