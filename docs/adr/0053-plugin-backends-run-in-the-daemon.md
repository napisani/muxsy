# A plugin backend runs in the daemon, behind the same build as its page

A widget is an isolated document. A native plugin is trusted: the person
who controls the watched directory can publish to paired browsers and **run
commands as the daemon user**. Neither a manifest nor the Lua runtime is a
security boundary. Use a private source directory, not a shared checkout.
This extends [ADR 0040](0040-web-plugin-trust.md).

The page cannot fetch an outside service under its own policy. Serving a
plugin-specific HTTP route would bypass the encrypted connection and pairing.
Instead the SDK calls `plugin.call` on that connection and names the loaded
generation. The daemon checks the generation and JSON schemas before passing
a call to the selected backend. Only compiled page assets are public, never
the Lua source or secret references. Resolve secrets in handlers, not in
browser code. Redaction is a guard against mistakes, not hostile code.

The plugin library checks both halves before selecting a build. A rejected
build leaves the previous one available. A browser that cannot load the new
module can keep rendering the old one but cannot call a mismatched backend.
Rollback and disable apply to both halves; browser safe mode skips only the
web half. When settings change, a backend that can no longer load must not
keep using removed secret references or tool grants.

The runtime contract is load, describe registrations, call a handler and
close. Lua uses the same bounded calls as configuration and automation
programs. Evaluation may declare handlers but cannot start work. Calls can
overlap, so durable state lives in per-plugin storage, not Lua globals.
Retiring a generation drains calls before disposal. The manager owns checks,
lifetimes and discovery; the daemon supplies routing, storage and scheduling.
No second scheduler or JavaScript runtime is needed.

A routed call is the plugin's, never an impersonation of its caller. It uses
the MCP control allowlist, not the paired page's authority. Event listeners
only receive notifications: a broken plugin must not veto a new Session.
