# Native apps around the daemon's page

**Status:** In progress. Phases 1 and 2 are built. The macOS and Android apps
work, and the iOS app does on a simulator
([ADR 0050](../adr/0050-native-apps-open-the-daemons-page.md)). Findings are from Wails v3.2.0
(December 23, 2026), its source, and a throwaway spike on December 29, 2026.

## Summary

Offer optional desktop, Android and iOS apps. Each is a thin Wails v3 app
that opens the page the daemon already serves. The daemon stays headless and
does not know the apps exist. UI stays in `web/`; decisions stay in the daemon.

Pair once and see every host. One daemon's page lists every linked host and
streams its terminals, for the browser and the apps alike
([One page for every host](#one-page-for-every-host)).

Wails is viable. Desktop is ready to build on. Android works after three
changes in files we own. iOS works on a simulator.

## The design

```
app (Wails, Go)                           daemon (unchanged)
┌─────────────────────────────┐
│ start page (bundled, small) │
│   pair one host, once       │
│            │ navigates      │   HTTP    ┌──────────────────────┐
│            ▼                │ ────────► │ page, assets, plugins│
│ the daemon's own page       │ ◄───────► │ /v1/noise            │
│            │ raw messages   │ WebSocket └──────────────────────┘
│            ▼                │
│ badge, notify, open, home   │
└─────────────────────────────┘
```

- **The page comes from the daemon, not the app.** It always matches the
  daemon's protocol, as [ADR 0029](../adr/0029-the-browser-client-is-served-by-the-daemon-and-pairs-like-a-host.md)
  intends. Plugins, pairing, the content security policy and storage work as
  in a browser. A UI change ships with the daemon, not with an app release.
- **The app passes `#native=macos|linux|windows|ios|android`.** The page sets
  `data-native` on `<html>` from it. CSS modules tailor from that attribute.
- **The page talks to the app through one file, `web/app/native.ts`.** It
  posts small messages and does nothing in a browser. Every message is
  optional, so an old app and a new daemon still work together.
- **Platform code goes in `native/` only when the web cannot do it.**

First messages:

| Message | App does | Source in the page |
|---|---|---|
| `badge` | Sets the dock, tray or app icon count | `summarize().needsYou`, which exists |
| `open` | Opens a link in the system browser | external links |
| `home` | Returns to the start page | **Switch host** in the Hosts menu and Settings, shown only in an app |
| `notify` (not built) | Shows a local notification | an agent starts waiting while the page is hidden |

### One page for every host

Linked daemons share sessions and agents, and route calls to the host that owns
them. A daemon also passes on its peers' live terminals, so one pairing reaches
every linked host. [ADR 0048](../adr/0048-a-daemon-passes-on-its-peers-terminals.md)
records the decision and [Hosts](../architecture/hosts.md#terminals-on-another-host)
how it works.

What a person does:

| Device | First run | After that |
|---|---|---|
| A computer running muxsy | Nothing: the app pairs with its own daemon | Every linked host is there |
| A phone | Opens one link from an always-on host | The same |
| A browser | Opens one `muxsy web` link | One tab |

The host is then a label and a filter, not a place to go.

That holds only when the host dials the others. A host shows only the peers it
links to, so when SSH keys are exchanged one way, one side's page lacks the
other. So the app does not assume a single home host: it keeps every host the
person paired, and **Switch host** is in the Hosts menu, where a missing host is
noticed. Three cases need it:

- **A one-way link.** Open the host that dials, or pair both.
- **The last host is off.** The start page says so and offers any other host
  the person has paired. Do not pair backups automatically at first.
- **Hosts that are not linked on purpose**, such as a client's machine. Pair
  each one; the app keeps the list and shows one at a time.

A pairing belongs to an address, so a phone that uses `.local` at home and
Tailscale elsewhere pairs twice. The start page asks for the Tailscale link
when there is one, since it works in both places.

### Alternatives for loading the page

| Option | Why not |
|---|---|
| Bundle `web/` in the app and proxy `/v1/` | The page and daemon can differ in version. The Wails asset server answers WebSocket upgrades with 501. |
| Proxy the page and carry the socket over Wails Streams | Streams put control data in headers. The Android host drops request headers and bodies, so Streams cannot work there in v3.2.0. |
| A loopback gateway inside the app | Another server and port, for nothing the direct load lacks. |

## What the spike showed

A Wails app opened a stand-in server that sends muxsy's page headers and uses
the same `websocket.Accept` rules. It did not run against a real daemon.

| Check | macOS `.app` | Android 17 emulator | iOS |
|---|---|---|---|
| Remote page loads under our policy | Yes | Yes, once cleartext is allowed | Not run |
| WebSocket echo | Yes | Yes | Not run |
| `localStorage` within a run | Yes | Yes | Not run |
| Page to Go, and Go to page | Yes | Yes | Not run |
| Builds on this Mac | Yes | Yes | Go archive compiles |

This Mac has no iOS simulator runtime and no signing identity.

Problems found:

1. **Sandboxed widgets can reach the bridge.** A `sandbox="allow-scripts"`
   frame posted a message to Go on macOS and on Android. macOS says it came
   from a child frame. Android gives the handler no origin or frame. From its
   source, iOS also drops the frame before the handler. Widgets hold
   agent-written HTML, so this must be closed before release. On Android the
   same object also exposes the general Wails runtime.
2. **Android blocks plain HTTP by default.** The manifest must allow it.
3. **Android serves `/wails/runtime.js` with the wrong type**
   ([#6014](https://github.com/wailsapp/wails/issues/6014)), so importing it
   fails. The start page must not import it.
4. **`SetURL` does nothing on Android.** The start page navigates itself.
5. **The origin Go receives is the full URL**, including `#pair=CODE`. Never
   log it.
6. **Nix's clang cannot link the desktop app here.** Builds need Apple's
   toolchain, and Android needs a newer JDK than the installed 11.

## Wails compared

| | Wails 3.2 | Tauri 2.13 | Capacitor 9 | Installed web page |
|---|---|---|---|---|
| Desktop | Stable since October | Stable | None built in | Browser only |
| Phones | Supported since December 23 | Supported since 2.0 | Its main purpose | Yes |
| App language | Go; reuses `api/apiclient` | Rust | Swift, Kotlin | None |
| Remote page | Works, by raw messages | Supported, scoped by capability | `server.url` is documented as not for production | Is the page |
| Remote push | None found in the source | Not checked | Official plugin | Needs HTTPS |

**Use Wails for all three, and hold the phones to a gate.** Go is the deciding
reason: the desktop app can reach the private socket and pair without a code.
Its phone support is six days out of experimental, its README still says
experimental, and we found no confirmed App Store app built with it.

The risk is small because the native side is small. If iOS fails its gate, a
Capacitor or plain `WKWebView` app can host the same page and `native.ts`.
Tauri's phone support is older, but it would add Rust to a Go project.

## Security

- The app creates a random token per launch and passes it in the page's URL.
  `native.ts` removes it from the address, as `takePairCode` does, and keeps it
  in `sessionStorage`. The app ignores messages without it. A sandboxed
  frame has an opaque origin and cannot read either place.
- On Android, replace the generated `addJavascriptInterface` with a listener
  that accepts only the main frame. The token alone does not protect the
  runtime that object exposes.
- Keep the message list short. No message runs a command, reads a file or
  returns a secret.
- Remove the camera and location permissions the Android template requests.
- The daemon's page is HTTP, as today. The apps neither improve nor weaken
  [ADR 0045](../adr/0045-noise-for-direct-network-connections.md).

## Phases

Each phase is useful if the next one never happens.

### 1. One page for every host (built)

Left over: saving a peer's widget to the library, and removing it, still reach
only the serving host.

### 2. The page learns about the apps (built)

### 3. Desktop

macOS is built, and was tried against a real daemon: it pairs with this
computer's daemon by itself, keeps the pairing, counts waiting agents while its
window is closed, survives a daemon restart, and pairs again after a revoke.

Linux shares the code. `make linux` builds a tar for `~/.local` with a launcher
entry and icon. On virtual displays, in Ubuntu and Arch containers, it pairs by
itself, types into a terminal exactly, counts in the tray, hides on close, and gives
Wayland the ID its launcher entry has.

Left: a real Linux desktop, above all its tray and an outside link; start the
daemon when it is not running; remember the window's place; `muxsy://` links; sign
and notarize the macOS app for another Mac.

### 4. Android

Built, and tried on an emulator: pairing by a pasted link, Back, the keyboard, a
minute in the background, changing hosts, and scanning the QR code `muxsy web`
prints. Google Play services scans, so the app asks for no camera permission; a
device without them pastes the link. On a tablet over Tailscale, it was installed
and paired by a link.

Left: the scanner on a physical device; the LAN; and keys that arrive in one burst, as from a paste or perhaps a swiped word,
which xterm.js repeats.

### 5. iOS

Built, and passes its gate on an iPhone simulator (iOS 27.3): pairing, the live
terminal, the on-screen keyboard, 75 seconds suspended, a relaunch, changing
hosts, outside links, and plain HTTP to a `ts.net` address. No other wrapper is
needed.

Left: scanning the code; a build for a device, with a signing identity; then a physical iPhone, over
the LAN, where iOS asks for leave to use the local network, and over Tailscale.

### 6. Alerts while the app is closed

A suspended app has no connection, so `notify` cannot reach it. Remote push
needs Apple and Google credentials and a relay, which conflicts with a
self-hosted daemon.

Use what exists: an `agent.asked` hook can call a push service such as ntfy.
Add a `muxsy://` link so a tap opens that agent. Wails handles such links on
desktop, but we found no handling in its iOS or Android hosts, so each needs a
small native addition.

## Not in scope

Merging daemons in the page, an offline mode, a second UI, the daemon inside the app, settings stored by
the app beyond its host list, and any daemon behavior that depends on an app.

## Open decisions

1. **Who are the phone apps for?** Recommended: you first, by direct install on
   Android and TestFlight on iOS, which needs a paid Apple account. App Store
   guideline 4.2 rejects a "repackaged website", so a public listing would
   need more native work.
2. **Is a hook and a push service enough for closed-app alerts?** Recommended:
   yes. The alternative is running a relay.
