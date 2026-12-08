# The daemon hosts trusted browser builds at named paths

A daemon can host several built browser clients without tying browser
admission to any particular UI. `capabilities.web` still controls browser
admission and networking. The separate startup `web` setting selects the
builds: `default_web_ui = true` opts the built-in UI in at `/`. The `apps`
table maps custom names to directories mounted under `/ui/`. The daemon serves
static output, not source trees or application servers.

All builds use the same origin and the same `/v1/` interface, including
pairing. Mounts separate URLs, not trust: only serve builds trusted with
browser credentials on that origin. A build cannot serve files outside its
configured directory through symlinks. The daemon does not interpret UI
preferences or require a particular build tool.

Keeping the bundled path at `/` preserves bookmarks when it is enabled.
`muxsy web` opens that path or the sole custom build; with several custom
builds and no bundled one the caller names which to open. We did not add a
chooser page or separate origins for trusted builds.

This extends [ADR 0032](0032-network-access-is-opt-in-and-independent-of-federation.md)
without changing federation or the scope of a browser pairing.
