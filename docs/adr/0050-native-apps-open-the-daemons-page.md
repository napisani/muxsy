# Native apps open the daemon's page

The desktop, Android and iOS apps are one Wails program in `native/`, a module of
its own. It opens the page a daemon serves, in the system's web view, and adds
only what a page cannot do: find the daemon on this computer and pair with it,
count waiting agents on the dock or tray, open a link outside, scan a pairing code, and
remember the hosts it is paired with. The daemon does not know the apps exist.

The page comes from the daemon rather than the app, so it always matches the
daemon's protocol ([ADR 0029](0029-the-browser-client-is-served-by-the-daemon-and-pairs-like-a-host.md)),
plugins and the page's security policy work unchanged, and a change to the UI
needs no new app. Linked hosts need nothing from the app either: one page shows
every host its daemon can dial ([ADR 0048](0048-a-daemon-passes-on-its-peers-terminals.md)).
Links can be one-way, so no host is sure to show the rest, and the app switches
between the hosts it is paired with.

The app names itself and a random token in the page's fragment, which is never
sent to the daemon. The page keeps the token for its session and sends it with
each message. Every frame in a web view can reach the app's bridge, a widget's
sandboxed document included, and only macOS says which frame did; a sandboxed
frame can read neither the address nor the storage. A web view also keeps a page
shown later from reading what the start page's origin answers, a pairing code for
this computer among it, except on Android, whose Wails host lets any site read its
answers and call its runtime. There the app replaces the bridge with a listener that
takes only the main frame, and refuses other origins and the runtime. A host once
opened knows the token until the app is restarted, which lets it at most show a
wrong count, open a web address or go to the start page.

Wails, because the app can use muxsy's own Go client. Its support for phones
left experimental status in December 2026, so the native side stays small enough to replace:
another wrapper would need the start page and three messages.

Rejected:
- Bundling the page in the app: it could differ in version from the daemon, and
  Wails' asset server takes no WebSocket.
- Passing the socket through Wails' Streams: its Android host drops the request
  headers they need.
- Tauri, which would add Rust; Capacitor, which has no desktop.
