# Verify a plugin in a paired tab without handing it to an agent

A successful compile says nothing about a component that fails to mount or
spills off a phone. Agents need evidence after each edit. A paired page can
also show unrelated messages, drafts and terminals. Making the page a remote
browser for agents would grant much more authority than measuring a plugin.
The widget execution API is not a precedent: it runs inside an opaque frame,
not in the application.

Use the paired page's existing build reports. Each tab samples mounted
contributions locally and sends only the surface, dimensions, visibility,
horizontal overflow and control counts with its viewport and a random tab
identifier. The daemon keeps recent samples in memory for the active build.
No DOM queries from agents, element text, labels, field values, images or
commands in this interface. Compile and runtime errors remain separate.
These observations are diagnostic hints, not proof of usability or a
security boundary against a [trusted plugin](0040-web-plugin-trust.md).

A preview opens the shipped app in another tab. It uses the same registry,
components and routes with a fixture daemon client and sample operation
answers. Only loading and diagnostics need the real connection. This costs
a lazy page chunk, not another daemon, browser service, executable or source
checkout. Optional browser tests can drive a separate test pairing. A preview
is **not** a sandbox: the watched source still publishes, the real backend
still runs and trusted code retains browser authority. Without an open tab,
report build and backend results only.

Keep ownership narrow elsewhere too. Muxsy owns navigation, draft state,
delivery and fallback rendering. Add typed replacement points for specific
presentation needs, not a second component tree or a generic editor protocol.
Context goes into visible text. Configuration remains in the person's Lua
file ([ADR 0044](0044-declare-settings-and-store-references.md)). Show the
schema; don't write the file. Discover Markdown beside installed source,
not by installing skills in each agent. Distribution and updates belong to
the person's existing filesystem or version-control workflow.
