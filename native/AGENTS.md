# muxsy native apps

One Wails program for macOS, Linux, Android and iOS that opens the page a
muxsy daemon serves ([ADR 0050](../docs/adr/0050-native-apps-open-the-daemons-page.md)).
Keep it thin. A feature belongs in `../web` unless a page cannot do it, and no
decision belongs here: those are the daemon's.

- `start/` has no Wails in it, so its tests need no web view: the start page
  (`start/page`, plain HTML, CSS and a script), what it asks, and `message.go`,
  the messages the daemon's page sends. `../web/app/native.ts` sends them; change
  the two together.
- `muxsy:scan` is the start page's alone, and `android/host.patch` answers it in
  the activity: the QR scanner is Google Play services', which only Java reaches.
- `desktop.go` and `mobile.go` are the native side. `ios` implies `darwin` and
  `android` implies `linux` in build tags.
- Reach the daemon only through `api` and `api/apiclient`.
- Never log a message, its origin or a page's address: each can hold a pairing
  code or the token.
- Tailor how the page looks in an app in `../web`, from `html[data-native]`.

`make macos`, `make linux`, `make android` and `make ios` build into `dist/`.
macOS needs Apple's command line tools and iOS needs Xcode. Linux needs GTK 4.10 or later and WebKitGTK 6.0, or
Docker from another system, and unpacks with
`tar -xzf muxsy-linux-ARCH.tar.gz -C ~/.local`. `make install` builds this
computer's app and installs it; the dotfiles' `muxsy-app` role runs it on every
`sys-update apply`, so it must work with no Docker, Nix or prompt. Android needs the SDK, an NDK and a JDK 17 or later in `JAVA_HOME`.
Android's project is copied from the Wails version in `go.mod` and patched with
`android/host.patch`, which fails if an upgrade moves what it edits. Try the iOS
app with `xcrun simctl install booted dist/muxsy-ios.app`; if no runtime is
listed, run `xcodebuild -runFirstLaunch`. In a Nix shell use `/usr/bin/xcrun`.

`make test`, part of muxsy's, also checks the types of the macOS, Linux and Android
code and that the patch fits, with none of their tools. `../e2e/web/native_test.go`
runs the start page against a real daemon's page in a browser. Nothing drives the
apps themselves yet: try a change by hand on each platform it touches.
