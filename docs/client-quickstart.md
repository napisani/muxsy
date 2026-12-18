# Build a Muxsy client

Start with one of the runnable examples in [`examples/`](../examples/). Both
use protocol 3.21 or later in the 3.x family. Neither depends on the bundled
UI or reads the daemon's database. The [API reference](api.md) lists every
call and its wire shape. If you're building with a coding agent, copy the
[builder skill](../skills/) for your client into the consumer project.

## Browser: a static session board

From the Muxsy module (`pub/muxsy/` in the monorepo), run `make web-example`.
It assembles the [static example](../examples/web) and compiles
[`sessionBoard.ts`](../web/examples/sessionBoard.ts) with the shared client into
`dist/session-board/`. That directory can be copied to the daemon's host; it
needs neither Node nor the bundled UI at runtime.

In the daemon's `init.lua` (normally `~/.config/muxsy/init.lua`, or the file in
`MUXSY_CONFIG`), add these entries. Merge them into existing tables rather
than replacing other apps or settings:

```lua
capabilities = { web = true }
web = { apps = { ["session-board"] = "/absolute/path/to/muxsy/dist/session-board" } }
ui_config = { ["session-board"] = { title = "My sessions" } }
```

Restart the daemon after enabling web access or changing a mount. If Muxsy is
not supervised, `muxsy web session-board` starts the daemon when needed. Run
that command and open its pairing link. The board shows current sessions and
updates when sessions come and go. It works without the bundled web UI or
inbound federation. Keep the listener on loopback unless you intend to reach
it from another device.

### Use the shared browser module in your own app

Run `npm ci && npm run build:client` from `web/` to produce
`dist/web-client/muxsy-client.js` in the Muxsy module. Copy that file beside
your own app's scripts and import `BrowserClient` and `takePairCode` from it.
Use a storage key specific to your app so it doesn't replace the bundled UI's
pairing. Call `pairWith(code)` for a new link, or `start()` to use a stored
pairing. Call `stop()` when the app no longer needs the connection; it also
cancels pending pairing without replacing saved credentials. If the app
submits another code while an exchange is pending, only the latest attempt
can replace the pairing.

The `update` callback receives `connecting`, `unpaired` and `offline`
updates, then `connected` with a list and `sessions` when the list changes.
Use `prepare` to fetch app-specific data on open and reconnect; the board
calls `rpc.uiConfig` there and interprets only its own `title`. Typed
consumers can import the source entry [`web/api/client.ts`](../web/api/client.ts).
Custom RPC calls accept an Effect Schema decoder or a Standard Schema v1
validator for each result. The JavaScript methods still return Promises;
Effect consumers can use `callEffect`,
`pairEffect` and `ticketEffect` without crossing a Promise boundary. The module
is an alternative to writing the wire flow below yourself.

### Wire flow

The browser uses the origin in the pairing link. `GET /v1/hello` describes that
host and lists configured builds in `web_apps`, including their entry paths.
A build can use relative assets from its entry page, as this example does,
or be built for its `/ui/<name>/` path. The API is always rooted at `/v1/`.

1. Read the one-time `#pair=CODE` fragment and remove it from the address.
   `POST /v1/pair` with `{"code":"CODE"}` to exchange it for a token. Store the
   token for this origin; don't log it or include it in a URL.
2. `POST /v1/ticket` with `Authorization: Bearer TOKEN` for each new socket.
   Open `/v1/rpc?protocol=3.21&ticket=TICKET` as a WebSocket. A ticket is
   short-lived and single-use. Send `Muxsy-Protocol: 3.21` on HTTP calls; the
   WebSocket uses the query parameter because browsers cannot set that header.
3. Send JSON-RPC 2.0 messages with distinct request IDs. Match responses by
   `id`; handle `events.event` notifications separately. After a disconnect,
   get a new ticket, read config again, and subscribe again. If the ticket
   endpoint refuses the token (`401`), ask for a fresh pairing link and check
   that web access is still enabled. A failed connection alone is not a
   reason to discard a token.

Only mount builds you trust. Paths do not isolate apps: all builds on one
origin can access that origin's storage and pairing tokens. Use loopback or
an appropriately secured connection; plain HTTP over a network does not
protect those credentials in transit.

## Terminal: a standalone session picker

The [Bubble Tea example](../examples/tui) uses Go 1.26 and imports only
`github.com/napisani/muxsy/api` and `github.com/napisani/muxsy/api/apiclient`
from Muxsy. From the Muxsy module directory (`pub/muxsy/` in the monorepo):

```sh
# Run in tmux or Rex if you want Enter to switch the calling client.
go run ./examples/tui
# Or build a normal executable to run from any directory.
go build -o /tmp/muxsy-example-picker ./examples/tui
```

Start the daemon separately if it is not running. Web access isn't required.
Use ↑/↓ to select a row, **p** to preview its active pane, and **Enter** to
switch. Outside tmux and Rex, listing and preview still work; there is no
multiplexer client to switch. Optionally add this to `ui_config`:

```lua
ui_config = { ["example-tui"] = { title = "My picker" } }
```

`apiclient.DefaultPaths` locates the private `daemon.sock` using
`MUXSY_RUNTIME_DIR` or the platform default. `Paths.Prepare` checks that only
this user can access its directory. `apiclient.Dial` then opens the socket
without a browser token and reports the negotiated protocol in `Client.Daemon`.
Use `apiclient.FetchHello` for discovery when you also need host details.
An app that owns daemon startup can opt into `apiclient.Connect` with a
starter instead. The example waits for a separately managed daemon so it
won't start a second one during an upgrade.

To build outside the Muxsy tree, copy `examples/tui/*.go` into a new directory
and point your module at a compatible Muxsy checkout. Use a path to the directory
containing Muxsy's `go.mod`:

```sh
go mod init example.com/session-picker
go mod edit -replace github.com/napisani/muxsy=/absolute/path/to/muxsy
go mod tidy
go build .
```

The resulting executable talks to the same daemon. It doesn't need to be
registered as a plugin.

### Hand off to a terminal

For `session.switch`, keep the target row's `id`, `host`, `short_id`, and
`name`, and pass the caller context from `api.CallerFrom(os.Getenv)`. That
context identifies the terminal to move, not the session to move it to.
Inside tmux it names the pane, or the caller's session for a popup. Inside
Rex it names the block and, when supplied, the client. The daemon moves that
client; it also handles switching to a peer on the same multiplexer. Allow
at least 30 seconds for the daemon to attach a new remote viewer, plus time
for the reply. If the reply is lost, the terminal might still switch; don't
automatically retry.

Outside a multiplexer, `CallerFrom` is empty. Listing and preview still
work, but there is nothing for `session.switch` to move. An app that wants
to attach a standalone terminal to a **local** tmux session can hand off to
`tmux attach-session -t <id>` on the server that owns the row. Don't pass a
remote session ID to local tmux or guess an existing client to move. The
example asks the user to run inside tmux or Rex instead of inventing an
attach path.

## Versions, policy, and connection recovery

Check the daemon's protocol before using a method added in a later minor
version. A different major version returns HTTP `426`; a missing minor
feature may be discovered from `/v1/hello` or from an unsupported call.
Ignore fields your client doesn't know. `Hello.caps` describes supported
methods, not permission. `Hello.capabilities` and the peer capability states
in the session list describe effective host policy. A connection's authority
is separate from both; the owning daemon has the last word.

| JSON-RPC code | What to tell the user |
| --- | --- |
| `-32601` or `1001` | The method or operation isn't supported here. Check the daemon version or the multiplexer on the host that owns the session. |
| `1023` | The owning host has disabled the capability. Reconnecting won't turn it on. |
| `1024` | This caller isn't allowed to act, even if the host supports the operation. |
| `1011` | The linked host is offline. Its cached rows aren't current; retry when it returns. |

For session identity use the host plus short ID, not the display name or bare
multiplexer ID. `local` means the daemon you queried; `local/s4` on two
separate daemons names different rows. Some methods accept a qualified string
like `buildbox/s4`; others take `host` and an ID in separate fields. See the
parameter types before constructing the request.

Read `ui.config` with your own client ID on open and after each reconnect. It
returns the Lua object or `{}` on that daemon, even for clients that show
linked hosts. Validate fields and apply defaults in your app; put no secrets
in `ui_config`. Keep remembered preferences separate (`ui.get`/`ui.set` if
you use them). The daemon doesn't merge preferences or notify the client when
this Lua block changes.

- **Start with a snapshot.** Call `events.subscribe` with empty params. Use
  its `list` and `seq` as a baseline, then process notifications after `seq`.
  Don't take a separate `session.list` before subscribing and assume there
  were no changes in between.
- **Resume from what you applied.** Save the `generation` and last applied
  `seq` with the cached list. Reconnect with `generation` and `after: seq`.
  Apply the returned `events` before live notifications. If the daemon
  returns `list` instead, replace the whole cache: the cursor was too old,
  or this is a new daemon generation. Both example clients resume. The Go
  picker uses `apiclient.Mirror`; the browser uses the shared module.
- **Or start fresh each time.** For a client that doesn't keep a mirror,
  request a new snapshot on reconnect. For small lists you can use
  list-changing events as a signal to fetch `session.list` again.
- **Separate observation from actions.** Show that a disconnected client's
  list is stale and reconnect with bounded backoff in long-running clients.
  Don't automatically replay a switch or a write just because its response
  was lost. Read the relevant state before deciding whether to retry.

To exercise recovery, leave a client open, stop the daemon, change that
client's `title` in Lua, then restart the daemon with the same socket path or
browser origin. The client should reconnect, show the new title, and replace
stale rows with the current list. Both examples exercise this sequence in
real browser and terminal [end-to-end tests](architecture/testing.md).
