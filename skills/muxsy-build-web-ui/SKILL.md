---
name: muxsy-build-web-ui
description: Build or mount a custom Muxsy browser client, such as a live session board or agent inbox. Use when implementing a web UI that pairs with the Muxsy daemon or ships as a named Muxsy web build.
---

# Build a Muxsy web UI

1. **Find the contract.** Work in the consumer's project. Locate a Muxsy
   checkout that matches the target daemon, or ask for its path or revision.
   Paths below start at the Muxsy module root (`pub/muxsy` in the monorepo).
   Read the Browser section of `docs/client-quickstart.md` and look at the
   static client in `examples/web/`. Use `docs/api.md` for additional methods
   and their permission, version, and error contracts. Keep the consumer's
   framework if it already has one.

2. **Use the shared connection code.** Run `bun install --frozen-lockfile && bun run build:client`
   from Muxsy's `web/` and copy `dist/web-client/muxsy-client.js` from the
   Muxsy module beside the consumer's app scripts. Use `BrowserClient` for
   ticket exchange, reconnect, and session replay. Pass an app-specific
   `storageKey` and use `takePairCode()` to remove the one-time code from
   the address. Call `pairWith(code)` if the link supplied a code, `start()`
   for a saved pairing, and `stop()` on teardown. Use the `connected` and
   `sessions` updates to render current rows. Keep cached rows visibly stale
   on `offline`; return to pairing on `unpaired`. Keep the host with each
   row ID. If the app needs a different transport, follow the quickstart's
   Wire flow: code to token, token to single-use ticket, then WebSocket.
   Use a timed read on an idle socket to detect a disconnect with no close event.

3. **Keep the app on its mount.** Build a static directory containing
   `index.html`. Use the app's `/ui/<name>/` prefix for assets and routing;
   call `/v1/` on the same browser origin. Use same-origin script files because
   Muxsy blocks inline and off-origin scripts and HTML `<base>`. Provide the
   `web.apps` entry and `capabilities.web` setting for the host's `init.lua`.
   Merge them with existing config. The built-in UI and federation are not
   prerequisites. A new mount or admission setting needs a daemon restart;
   replacing files at an existing mount does not.

4. **Keep app settings separate from host authority.** Read `rpc.uiConfig`
   in `prepare` on each connection if the app has a Lua settings block.
   Interpret and default its fields in the app. Store no secrets there.
   Show unsupported, disabled, forbidden, and offline as distinct outcomes.
   Don't infer permission from method support, or resend a write on reconnect.
   Mount only trusted builds: each path on an origin can access that origin's
   credentials. Keep codes, tokens, and ticket URLs out of logs and screenshots.

5. **Verify the built app.** Mount the built directory in a test daemon and
   open the link from `muxsy web <name>` in a fresh browser context. Check
   that the link pairs, the assets load at the named path, and a new session
   updates the page. Leave it open through a daemon restart at the same origin;
   it should reconnect with the saved pairing, replace stale rows, and reread
   its Lua settings if configured. If testing revocation, use the test pairing.

Report the build command, the directory to mount, the Lua entries, and the
pairing command. Say which behaviors you verified against the test daemon.
