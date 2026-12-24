# The daemon builds plugins itself

The daemon compiles a plugin's TypeScript, JSX and CSS modules with esbuild,
linked in as a Go library. The first version ran a separate Node program on
the daemon's PATH. Anyone without it had a plugin directory that silently
did nothing, and muxsy is meant to be one binary that needs no toolchain.

This adds one Go dependency and about 4 MB to the binary. Building takes
milliseconds and always answers the same way for the same source, so a
failed build waits for an edit instead of retrying.

The page's build uses Vite and lists the names its SDK exports beside the
page it embeds. Plugin builds check imports against that list. A plugin that
needs a newer muxsy fails its build and names the missing export, instead of
breaking in the browser. A binary built without the page has no list and
leaves those imports unchecked.
