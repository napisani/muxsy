# The muxsy daemon API

Every muxsy client talks to its host's daemon through this API and nothing
else: the picker (`muxsy tui`), the session, agent and host commands, and the
MCP server (`muxsy agent mcp`). A new client, such as a web or phone view,
needs only what this page describes. In Go, import
`github.com/napisani/muxsy/api` for the types and
`github.com/napisani/muxsy/api/apiclient` for a client that connects, starts
the daemon when none runs, and keeps a subscription's list current. See the
[client quickstart](client-quickstart.md) for runnable examples and connection
recovery.

The daemon serves facts: sessions, agents and their states, settings.
Presenting them is the client's job. The daemon promises no order for
sessions, and sends no icons or quick-jump tags; the picker sorts by recency,
draws agent states as icons and gives sessions tags. Text that came from
another host is already stripped of control characters, but an agent's
screen and reply are not: strip them before writing to a terminal.

## Reaching the daemon

Each user's daemon listens on a unix socket, `daemon.sock` in its runtime
directory: `$MUXSY_RUNTIME_DIR`, else `~/Library/Caches/muxsy` on macOS and
`~/.cache/muxsy` elsewhere. The directory is private to the user, and a client
checks that before trusting the socket. With no daemon listening, a client
may start one by running `muxsy daemon`; `apiclient.Connect` does that,
letting one client at a time start it.

| Path | Method | Purpose |
| --- | --- | --- |
| `/v1/hello` | GET | the daemon's `Hello`: protocol, methods (`caps`), version, pid, host, network port, the multiplexer it watches, `tmux` or `rex` (3.13; left out before, meaning tmux), or `zellij` or `wezterm` (3.40), the network listener's address, `listen` (3.14), and whether its panes stream over the encrypted network connection, `terminals` (3.15), the daemon's effective `capabilities` separate from supported methods (3.19), and configured browser builds as `web_apps`, a list of `{name, path}` entries (3.20). `dev_feedback: true` advertises browser feedback (3.35); `capabilities.feedback_collection` (3.36) reports the same live opt-in to local MCP clients even when web access is off. Absent means off. |
| `/v1/rpc` | GET | JSON-RPC WebSocket on the private socket or for an SSH-forwarded peer on loopback |
| `/v1/mcp` | GET | the same JSON-RPC transport restricted to the configured MCP tool policy; private Unix socket only (3.19) |
| `/v1/notify` | POST | tmux's hooks report a change; unix socket only. A Rex host's daemon follows Rex's events itself |
| `/v1/agent` | POST | agents' adapters report, one JSON object a line; unix socket only |
| `/v1/noise` | GET | encrypted WebSocket for pairing, tickets, RPC and [terminals](#terminals) |
| `/v1/pair` | POST | loopback peer only: exchange a one-time code for a token |
| `/v1/ticket` | POST | loopback peer only: exchange a bearer token for a one-use ticket |
| `/`, `/ui/<name>/` | GET | configured browser builds: the optional bundled app at the root and named static builds below `/ui/`; network listener only (3.20) |

Configured peers pair through SSH, forwarding to loopback. They use the
loopback HTTP exchanges and spend a ticket at `/v1/rpc?ticket=...`.
Only the Unix socket mints codes. The listener admits local, private and
tailnet addresses only. Browser credentials cannot authorize peer
administration or a forwarded agent identity, even over an encrypted socket.

### Direct network transport (4.0)

Browsers and Go clients dialing a TCP address use a fresh WebSocket at
`/v1/noise?protocol=4.0` per operation. Only the protocol goes in the URL.
Run `Noise_NN_25519_ChaChaPoly_SHA256` with the ASCII prologue `muxsy/1`.
The client initiates. Send each handshake message in its own binary WebSocket
message, with empty payloads (32 bytes, then 48 bytes). No credentials
before the handshake completes. NN protects against passive recording,
not active impersonation. The HTTP page, assets and hello remain public.

Each subsequent binary WebSocket message holds one application message.
Split its bytes into chunks of 65,518 bytes, with a possibly shorter last
chunk (one empty chunk for an empty message). Prefix each chunk with a
byte: 1 for UTF-8 text, 2 for binary, OR 0x80 on the last chunk. Encrypt
each prefixed chunk as one ordered Noise transport record with empty
associated data. Concatenate the ciphertexts: all except the last are
65,535 bytes. Check every tag, type and final bit before delivery. Close
on any failure; never retry in plaintext. Close reasons are not encrypted
and must not contain application data.

The first application message is a JSON text request (up to 4 KiB, within
five seconds including the handshake). The encrypted JSON reply has a numeric
`status` (HTTP meanings). On 200:

| Request | Additional reply fields and next steps |
| --- | --- |
| `{"op":"pair","code":"…"}` | `id`, `token`; store the token per origin, close |
| `{"op":"ticket","token":"…"}` | `ticket`; close. Single use, expires in 30 seconds |
| `{"op":"rpc","ticket":"…"}` | Continue with JSON-RPC text messages |
| `{"op":"terminal","ticket":"…","pane":"%12"}` | Continue with text controls and binary data. A browser may add `host`, a linked host whose pane it is (4.3) |

A 401 on a ticket purchase means the token was refused. A transport error
does not invalidate a saved pairing. Get a new ticket for every reconnect.

## Versions

A protocol version is `major.minor`, sent as the `Muxsy-Protocol` header on
every request and upgrade, and answered the same way. Minor versions only add
methods and fields; a client ignores fields it does not know. A daemon refuses
a client of another major version with `426 Upgrade Required`, naming its
host in `Muxsy-Host` and saying which side to upgrade. `apiclient.Connect`
also refuses a daemon older than itself, which may lack what it needs. The
current protocol is `6.2`. Upgrade participating daemons together, reload
open browser tabs and rebuild custom clients with the matching browser
module. Stored typed pairings still work. Stop older clients before
upgrading: their requests may disclose a token even if the daemon refuses it.

Protocol 6.0 removed the whole-state write of `widget.state` (`state` and
`expected`): a widget's state now changes only by a merge patch.

A method or field marked `(3.N)` below needs protocol 3.N. A daemon asked to
forward such a call to an older peer refuses it with `1001`, naming the host
to upgrade, instead of sending a call the peer would read differently. muxsy
keeps no compatibility with older protocols beyond that refusal: all hosts are
upgraded together, and the daemons are restarted after an upgrade.

## Calls

One WebSocket carries JSON-RPC 2.0 requests and their responses, which may
arrive in any order; batches are not supported. A message is at most 16 MiB.
Errors carry JSON-RPC's codes, and muxsy's own, which a client may act on
without reading the message:

| Code | Meaning |
| --- | --- |
| `1001` | the daemon does not serve this (no agents tracked, no other hosts), the host that would answer runs a muxsy too old for the call, or runs another multiplexer; the message says where to upgrade, or names both multiplexers |
| `1002` | the session is gone |
| `1003` | a host window's client has not attached yet, so retry |
| `1004` | no terminal shows the caller's session or pane |
| `1005` | the host is not in the hosts list |
| `1006` | the session was renamed since the caller saw it; refresh first |
| `1007` | no session has the address |
| `1008` | the address names several sessions; use an id |
| `1009` | the session runs no agent |
| `1010` | a send may not have reached its agent, so no turn is known to be its |
| `1011` | another host's daemon cannot be reached now |
| `1012` | the repo's `.muxsy.lua` is not trusted as it is now; run `muxsy repo trust` |
| `1013` | the worktree exists, and the call did not ask to open it |
| `1014` | a worktree's removal was refused, and it is kept; the message says why |
| `1015` | a merge or rebase stopped on conflicts; `data` is a `ConflictData`: the files, and the worktree to resolve them in after a rebase |
| `1016` | no automation has the address |
| `1017` | another automation of the host has the name, from `init.lua` or the API |
| `1018` | `init.lua` defines the automation, so only `init.lua` changes it |
| `1019` | `agent.input` to an agent that waits on nothing; `agent.send` messages it |
| `1020` | the agent's screen is not the one `agent.input` named; `data` is an `InputResult` of the screen now |
| `1021` | an agent or a hook or automation command tried a human-only action: answering, marking, removing queued messages, recovering failed launches, restoring or discarding a layout |
| `1022` | `restore.run` found no pinned layout: the multiplexer has not restarted since muxsy saved one, or it was discarded |
| `1023` | the owning daemon disabled this capability |
| `1024` | this caller is not allowed to use the operation |

`apiclient` decodes them as `*api.Error`, which `errors.Is` matches against
`api.ErrSessionGone`, `api.ErrNoClient` and the rest by code.

A session's address is its short id or name, after `host/` for another
host's: `s4`, `web`, `supermicro/s2`. An agent's is its id, its pane, or a
session holding one agent, the same way: `a3`, `supermicro/a3`. A call that
moves the caller's terminal names it with a `Caller`: the tmux client, the
pane the command runs in, or, in a tmux popup, the session its client shows;
in Rex, the block the command runs in and the app in `$REX_CLIENT`; in Zellij,
the pane as `session:terminal_N` (3.40); in WezTerm, the pane (3.40). From 3.13
it also names the caller's `multiplexer`, and a daemon watching another refuses
the call with `1001`.

### Which host answers

Calls about one host's sessions, agents, repos or worktrees are answered by
that host's daemon. A call names the host in `host`, empty or `local` for the
daemon's own, or addresses something already qualified (`supermicro/s2`), and
the daemon forwards it over its link. Paths in a forwarded call are the other
host's: absolute, or starting with `~` for its home directory. Agent,
send and wait ids in a forwarded result come back qualified (`supermicro/a3`,
`supermicro/m7`); a session id stays that host's own, used with the host the call named. A
forwarded call an agent made names it in `from`, so that host's audit log
records who did it. A host not in the hosts
list is code `1005`, one not reachable now `1011`, and one whose muxsy is too
old for the call `1001`.

| Routed by | Methods |
| --- | --- |
| `host` | `session.create`, `session.recover`, `session.preview`, `session.changes`, `session.files`, `session.file`, `session.search`, `session.cancel_search`, `repo.*`, `worktree.*`, `agent.kinds`, `agent.stopped`, `automation.add`, and `agent.spawn` (else the host of its `in` session) |
| the address | `session.remove`, `session.set`, `agent.send`, `agent.send_status`, `agent.read`, `agent.history`, `agent.input`, `agent.wait`, `agent.fork`, `agent.resume`, `automation.remove`, `automation.update`, `automation.set`, `automation.run`, `automation.runs` |

Every other method is answered by the daemon called: `session.list`,
`events.subscribe`, `automation.list` and `host.check` already cover every
host.

### Local configuration (3.47)

Only the private socket can inspect or reload this daemon's configuration.
MCP read-only allows inspection and validation; reload requires control.

| Method | Params | Result |
| --- | --- | --- |
| `mesh.status` | optional `host` (3.47) | `MeshStatus`: SSH login checks for one or all configured peers from the local host, without changing keys. |
| `config.show` | none | `ConfigStatus`: host, path, resolved source and existence on disk, last load problem, declared setting names and last good settings summary including defaults. Startup options describe requested policy; check the running capabilities separately. |
| `config.validate` | none | `{}` after evaluating the file on disk without installing it, or a diagnostic. Normal file watching continues. |
| `config.reload` | none | `ConfigStatus` after checking disk and applying changes, or an error retaining the last good settings. |
| `config.types` | none | `ConfigTypes`: LuaLS definitions in `lua`, not user source. |

### Guides for agents (6.0)

The guides a daemon ships for the agents that extend muxsy, embedded in its
binary so they match its build. Any caller may read them.

| Method | Params | Result |
| --- | --- | --- |
| `docs.list` | none | `Docs`: each guide's `id`, `title`, `summary`, size in `bytes` and optional `sections`. |
| `docs.read` | `DocsReadParams`: `doc`, an id from the list; optional `section` heading or `declarations: true` for `sdk` | `Doc`: Markdown in `text` (including enabled plugins' README as ID and docs/topic.md as ID/topic) or the SDK's complete TypeScript declarations. An unknown id is `-32602`, naming the ids there are. |

### Sessions

| Method | Params | Result |
| --- | --- | --- |
| `session.list` | none | `SessionList`: every host's sessions, the ones `session.listing` hooks hide marked `hidden`, the configured categories, the built-in `facets` (4.2), other hosts' link states, every host's agents, its effective capabilities and those last reported by each peer, whether each peer streams its `terminals` (4.3), and warnings such as an `init.lua` that failed to load |
| `events.subscribe` | `SubscribeParams` | `SubscribeResult`, then `events.event` notifications; see Events |
| `session.switch` | `SessionSwitchParams` | `{}`; moves the caller's client, opening a window onto another host when the session is there; `window` shows one of the session's windows (3.4). From a Rex host, the Rex app shows another Rex host's session itself (3.13). A session on a host of another multiplexer is `1001` |
| `session.create` | `SessionCreateParams` | `Created`, after `session.creating` hooks; `dir` starts it there, `~` for the host's home (3.1); `unique` takes the name, or it with the first `-N` no session of the host has, hidden ones too (3.2) |
| `session.recover` | `RecoverParams` (3.30): optional `host`, session short ID `session`, `pane`, failed `run`, `action` (`retry`, `shell` or `dismiss`), optional `resend` and `last` | `Recovered`: new `run` on retry, `send` if queued, optional `warnings`. For people only. A dead managed tmux pane advertises `failure` with launch ID `run`, agent `kind`, and flags `startup` (no readiness report), `retry` and `resend`. Only retry accepts `resend: true`, only for the original dropped first send. Dismiss requires `last: true` exactly when it would remove the session. The owning host rechecks the target before acting. |
| `session.remove` | `SessionRemoveParams` | `Removed`, after `session.removing` hooks; a refused removal is a `Removed` with its `failure`, not an error. When removing the local popup’s own session, `client` identifies its terminal for later switches (3.31). |
| `session.set` | `SessionSetParams` | `{}`; sets `category`, `alert` or `remove-blocked`, an empty value clearing it, or one label with `label` (4.2): `key=value` sets it and `key=` removes it. A key is as an agent label's and not a built-in facet's. The synthetic missing-category label is not an assignment (`-32602`); a declared category named Uncategorized remains valid |
| `session.refresh_metadata` | none (3.31) | `MetadataRefresh`: forced lookup results for all visible sessions across hosts and `failed` count. One pass per connected daemon, one session at a time with a 250 ms pause between sessions. An overlapping request returns `already_running: true` without starting or queuing another pass. |
| `session.enrich` | `SessionEnrichParams` | `SessionEnrichResult`: each lookup's state and the session's metadata with every answer applied |
| `session.preview` | `SessionPreviewParams`; optional `pane` (3.37) names one of the session's panes, which must be in `window` when both are given | `SessionPreview` (3.4): `pane` when given, else the active pane of the session's shown window, or of `window`, and its visible screen (plus up to 100 history lines for a dead tmux pane in 3.30) with colors as escape sequences, which a client must filter before drawing |
| `session.changes` | `SessionChangesParams` (3.18): `session`, `pane`, optional `host`, `contains`, `path`, `full_context` (3.24), and either `comparison` or `handle` (3.27) | `SessionChanges`: Git checkout root and changed paths, by default against `HEAD` (the empty tree before the first commit), including non-ignored untracked files. A file supplies its status and a patch, `deferred` if its patch must be requested separately, or a reason no text is available. `path` selects one literal checkout-relative changed file, not an arbitrary filesystem path. `contains` matches after-side changed-file text with a Go regular expression, case-insensitive unless it includes an uppercase letter; search does not send matching file contents beyond the usual patch. `unsearched` counts files skipped by content search. `full_context` requires an exact changed `path` and no `contains`; the response echoes it and returns all context for that comparison, subject to preview limits. Renames Git detects include `previous_path`. The checkout itself is always resolved from the named pane. |
| `session.files` | `SessionFilesParams` (3.32): `session`, `pane`, optional `host`. In 3.33 add `directory` (empty for root) or `find` (fuzzy path query), optional `expected` checkout and `offset`. In 3.34 optionally restrict pages by `kinds` or request `count_kinds: true` alone for whole-worktree `kind_counts`. | `SessionFiles`: live `checkout` identity, eligible relative `paths` and optional `directories`. Directory pages return up to 1,024 immediate children; find pages return up to 200 files across the checkout. Pass `next` as `offset` for more; refresh after changes. Omitting both modes requests the legacy flat listing (2 MiB). |
| `session.file` | `SessionFileParams` (3.32): as above with `checkout`, `path` | `SessionFile`: UTF-8 text and content fingerprint for one exact eligible path, up to 1 MiB. A changed checkout requires reopening Files. |
| `session.search` | `SessionSearchParams` (3.32): as above with `checkout`, `query`, optional `regex`, `case_sensitive`, `include`, `exclude` | `SessionSearch`: one result per matching line (path, 1-based line and preview). Case-insensitive literal by default, optional Go regex and comma-separated path globs. Reports skipped files and truncation at 500 hits or the scan budget. Supply a unique optional `search_id` (3.33) to allow cancellation. As with file pages, `kinds` (3.34) selects from `Implementation`, `Tests`, `Docs`, `Config` before limits; omitted means all and `[]` matches none. |
| `session.cancel_search` | `SessionCancelSearchParams` (3.33): `search_id`, optional `host` | Stops the corresponding active scan on the owning daemon. Returns `{}` even if it already finished. |
| `session.diff_context` | `SessionDiffParams` (3.25): `session`, `pane`, optional `agent` run ID, optional `comparison` (3.29) | `SessionDiffContext`: checkout root for a live pane, optionally its live agent kind and conversation ID. Explicit worktree, published and everything selections return the same resolved `comparison`, `before` and either `after` or `live: true` as session.changes, without a handle. Older viewers omit the selection. The explicit run, when given, must match that pane; it never substitutes another agent. Only a person on the owning daemon's local socket may call it. It does not launch a process or return a transcript. |

A session's `windows` carry, from 3.10, each window's `size` and `layout` (a
tree of pane ids: a leaf has `pane`, a split has `first` and `second`, with
`horizontal` when the second is beside the first and `percent` of the whole it
takes) and each pane's `active`, `dead`, `dir`, `program` and `rect`; a field
the multiplexer cannot read is left out. Text in them from another host (a
window's name, a pane's directory and program, a layout's pane ids) has its
control characters removed, and a layout nested more than 64 deep is dropped.

#### Keeping a comparison open (3.27)

Send `comparison: "worktree"` to open or refresh a review. The result adds
`review`: a temporary `handle`, stable `key`, `comparison`, opaque `before`
version and `live: true`. Send just the handle in place of the selection,
with the same host, session and pane, for subsequent reads. Paths, context
and searches use the original base even after another commit. Live files
can still change. The key scopes Viewed marks; it is not a read handle.

The owning daemon rechecks the pane and checkout. Unknown selections,
combining selection and handle, and expired or mismatched handles are
invalid parameters. A restart or eviction requires an explicit refresh.
A relay refuses to forward a selection or handle to an older peer. Clients
must check the returned review: older daemons can ignore unknown fields.
Omitting both fields retains the single-request worktree operation.

#### Comparisons with what is published (3.28)

Use `comparison: "published"` or `"everything"` with the same session and
pane. No repository, number, path to a checkout, or ref is accepted as a
selector. The session host resolves the review the line tracks, or the one open from
it. Both results add `review.published` with `id`, `label`, `noun`, `repository`, `base_line`,
`base`, `head_repository`, `head_line` and `head` from the forge.

- `published`: `before` is the unique merge base of the two published
  versions, `after` is the published head, and `live` is false. No local
  edits or untracked files enter the diff or search.
- `everything`: `before` is the merge base of the published base and local
  revision at open. The local revision must contain the published head.
  `live` is true, with no `after` version. A branch, upstream or local
  revision change requires a refresh. The key includes the verified local
  revision so a new commit cannot inherit annotations from the old tip.

Follow-up calls send only the handle and ordinary scope/query fields.
Opening or refreshing resolves fresh identities; reading a handle does not
contact the forge. Missing objects, ambiguous matches and unsupported
hosts return errors, never a different comparison.

### A client's own settings

| Method | Params | Result |
| --- | --- | --- |
| `ui.config` | `UIGetParams` (3.21): `ui`, the client ID | The JSON object declared for that client in this daemon's `ui_config`, or `{}` when unset. Read-only; separate from remembered state. Not forwarded to peers. |
| `ui.get` | `UIGetParams` | the settings the named client keeps, as a JSON object of strings |
| `ui.set` | `UISetParams` | `{}`; an empty value removes the setting |
| `web.plugins` | `PluginParams` (3.42): optional action (`rollback`, `disable`, `enable`), id and expected active digest | `PluginStatus`: each plugin's source, active and previous builds, whether it is disabled and its last build problem, and `errors` (6.0), by plugin ID, what the active build hit in a browser. `loaded` names builds seen by browsers, `backends` gives serving generations, registrations, configuration problems and logs, and `settings` is the paired page's public configuration. In 6.1 a backend may include `settings_schema` (up to 32 KiB); local people and agents also get `layouts` by plugin id for the active build. A paired browser or an agent (6.0) reads; only a local person names an action. |
| `plugin.call` (6.0) | `plugin`, `operation`, optional JSON `params` and `generation` (rejects a stale caller) | `{result}` from this host's plugin. No peer forwarding. |
| `plugin.tools` (6.0) | none | `{tools, instructions?}` for MCP control. Each tool has a name, plugin, description and optional object input schema. Hello's `plugin_tools` changes with this inventory. |
| `plugin.tool` (6.0) | `tool`, optional JSON `input` | `{result}` from the named plugin tool. Disabled tools cannot be called. |
| `web.plugin_new` (6.0) | `PluginNewParams`: a namespaced `id` and a `title` | `PluginNew`: the directory and files written into the host's trusted plugin directory, which the daemon then builds. A local person or an agent; an ID that is taken is refused. |
| `web.plugin_report` (6.0) | `PluginReportParams`: id, active build, `loaded` or error (1000 bytes), optional `layout` (6.1) | `{}`. A paired browser reports what a plugin's active build hit; 20 distinct errors are kept until the build changes. A layout requires `loaded` equal to `active`, a random 24-hex `tab`, viewport `width` and `height`, optional `preview`, and up to 32 `mounts` (surface, width, height, visible, overflow, buttons, links, inputs). Empty mounts clear the sample. The daemon sets `at` and keeps up to 128 samples for 15 seconds. |
| `widget.open` | `WidgetOpenParams` (3.41): title and html or template, optional data (6.1: 1 MiB HTML and 256 KiB data). Include id to revise, by any agent in the Session; a title, HTML or data left out stays as it is. `revision` refuses if it changed, and `edits` replace exact text in the HTML (3.45). A `title` given with a `template` replaces the saved one (6.0). | `WidgetRef` for the calling run's live Session. Local person names an exact run; no peer creation. |
| `widget.templates` | none | `WidgetTemplates`: `WidgetLibraryEntry` values with library folder IDs and titles on this host, with a `digest` of both files (3.46). |
| `widget.use` | `WidgetUseParams` (3.43): local Session, pane, template, listed digest for a fresh copy (3.46), optional JSON data (defaults to `{}`) and exact live run in that pane | `WidgetRef`: paired browser only. Returns the Session's widget of that template when it has one, else opens an empty one, which the next agent to open the template fills (3.45). |
| `widget.read` | `WidgetReadParams` (3.45): id, or none to list; with id, an optional `revision` (6.0) | `WidgetList`: the calling run's Session widgets without their HTML, data and state, or the one named whole, with the `errors` it hit and `versions` (6.0), the earlier revisions whose HTML is kept, the last twenty. With `revision`, its `html` is the HTML that revision had. |
| `widget.report` | `WidgetReportParams` (3.45): id, revision, error (1000 bytes), optional host | `{}`. A browser reports what a widget hit; 20 distinct errors are kept until it is revised. |
| `widget.list` | `WidgetListParams`: session, optional host, since, `index`, `id`, `known_revision` | `WidgetList`: generation and Session widgets (omitted when unchanged or empty). |
| `widget.state` | `WidgetStateParams` (6.0): id, revision, optional host and `patch`, a JSON merge patch (RFC 7386) | `WidgetState`: the `version` and `state` after the change. The patch is merged into whatever the state is, up to 1 MiB, so changes to different keys never refuse each other. |
| `widget.merge` (6.0) | `WidgetMergeParams`: id and `patch`, a JSON merge patch | `WidgetState`. Merges into a widget of the calling run's Session, without a new revision. Local person names an exact run. |
| `widget.frames` (6.0) | `WidgetFramesParams`: id | `WidgetFrames`: one `WidgetFrame` for each browser frame that has the widget open: `frame`, `by` (its pairing), the `revision` it shows, `width`, `height`, `visible` and `since`. For the calling run's Session. |
| `widget.run` (6.0) | `WidgetRunParams`: id, frame, `code` (the body of an async function, 64 KiB), optional `wait_ms` (10000, at most 60000) | `WidgetRan`: `ok` and the `value` the code returned through JSON (6.1: up to 1 MiB), or `error`: what it threw, a frame that is not open, or no answer in time. For the calling run's Session. |
| `widget.attend` (6.0) | `WidgetAttendParams`: id, revision, optional host, `frame`, `width`, `height`, `visible` | `WidgetAttention`: empty after 20 seconds, or a `call` and the `code` to run. A browser holds one for each frame it shows, which is how the daemon knows the frame is open, and sends `closed` when the frame goes. |
| `widget.answer` (6.0) | `WidgetAnswerParams`: optional host, `call` and a `WidgetRan` | `{}`. A browser answers the code a frame ran. |
| `widget.pin` (6.0) | `WidgetRef`: id and revision of a Session's widget | `WidgetRef` of a copy on this host's Home, with its title, HTML, data, state and the agent identity that made it. Local paired browser only. A host keeps up to 24 and 12 MiB total. |
| `widget.pinned` (6.0) | `WidgetPinnedParams`: optional host, since, `index`, `id`, `known_revision` | `WidgetList`: the host's pinned widgets, each with its `identity` (omitted when unchanged). `widget.state` and `widget.attend` take a pinned widget too, and the creating agent identity can use its id with `widget.read`, `widget.open`, `widget.merge`, `widget.frames` and `widget.run`. A send from the copy can wake that identity. |
| `widget.unpin` (6.0) | `WidgetRef` | `{}`. Local paired browser only. |
| `widget.save` | `WidgetRef`: id and revision | `WidgetTemplate`: add the title and HTML to the local paired browser's Widget library. |
| `widget.remove` | `WidgetRemoveParams` (3.46): session, id, revision and expected state version | `{}`: local paired browser only. Remove this Session's copy and its cached state, not its library files. |
| `widget.library.remove` | `WidgetLibraryEntry` (3.46): template, title and digest from `widget.templates` | `{}`: local paired browser only. Delete index.html and widget.json and the folder if empty. Live copies keep their contents and lose their library association. |
| `ui.feedback` | `UIFeedbackParams` (3.35): 32 lowercase hex digits as `id`, nonblank `message` (16 KiB), optional `target` (1 KiB), `context` with RFC 3339 `captured_at`, `view`, `layout` (phone, tablet or desktop), positive CSS pixel `width` and `height`, and string map `details` (16 KiB formatted metadata limit) | `{}` once the private Markdown note exists. Only browser pairings on a daemon with `dev_feedback = true`; never forwarded. An identical retry is safe, even after an upgrade or at capacity; an existing ID cannot be overwritten. New notes are limited to 10 per minute per daemon and 500 in the inbox (error `1023`). |

In 6.1, poll `widget.list` and `widget.pinned` with `index: true` and the
last generation as `since`. A changed generation returns an ordered `index`
of id, revision, state version and optional template, not whole widgets.
An omitted index on a changed generation means empty. Read each changed
item by `id` without `since`; when `known_revision` matches, reuse the cached
HTML and data (the reply has `""` and `null` respectively). Retry discovery
if the item disappeared. A whole-list request too large for one frame fails
with invalid parameters instead of dropping the connection.

The daemon stores UI settings without reading them, under the client's name: the
picker keeps `sort`, `category` and `tags` under `picker`. Names are lower
case letters, digits, `_`, `.` and `-`; a client keeps at most 64 settings of
at most 64 KiB each.

### Agents

| Method | Params | Result |
| --- | --- | --- |
| `agent.send` | `SendParams` | `Send`: queued for the agent, typed in only between turns. `agent` may be an identity (`g3`, 3.39): the message goes to the run that has its conversation open, or to the resumed run's first prompt while a resume is starting; a stopped identity is `-32602` unless `wake` (3.39), which resumes it, as `agent.resume` does, with the message as its first prompt, and answers that first prompt's `Send`. A person's call may name the `widget` in the agent's Session it was sent from, which the agent is told, or anything else as `via` (3.45) |
| `agent.send_status` | `SendStatusParams` | `Send`, as it stands now. A queued Send behind another pending Send reports the first pending ID and any hold reason in `reason`. An indeterminate Send, or one a stopped daemon left submitting, holds later Sends for the same agent until the agent has begun and ended a turn since, or a person dismisses it; the hold reason names it. |
| `agent.queue` | `QueueParams` (3.45): `agent` | `Queue`: the `sends` the agent has yet to take, oldest first: waiting or being typed, `dropped` ones until a person removes them or a week passes, and an `indeterminate` one until a turn settles the doubt or a person dismisses it (`dismissible`, 3.51). `message` is what the sender wrote; `from`, `automation` or `via` says who sent it or through what |
| `agent.unsend` | `UnsendParams` (3.45): `send` | `Send`, now `removed`; an `indeterminate` one (4.1) keeps that state, is no longer queued or `dismissible`, and no longer holds later Sends. `-32602` while muxsy is typing it or once it is submitted. Only a person may call it: an agent's call, one another host forwards for an agent, or one from a command this daemon runs for a hook or automation is `1021` |
| `agent.wait` | `WaitParams` | `WaitResult`: `reached`, `needs_input`, `exited`, `timed_out`, or `pending` after about 25 seconds (or at once, if the daemon could not save the answer), when the caller calls again with its `wait_id`; once answered, every call gives the same answer |
| `agent.read` | `ReadParams` | `ReadResult`: the agent's screen, or with `last_reply` its latest answer, empty before it has written its session file; `screen_hash` names the visible screen and cursor for `agent.input`, and `colors` reads the visible screen with its colors as escape sequences (3.8) |
| `agent.history` | `HistoryParams` (5.1): `agent`, optional `limit` (10 turns, at most 50), `before` and `detail` (6.0; includes recorded call ids, inputs and outputs where available) | `History`: `turns`, oldest first, and `older`, which is `before` for the page in front. A turn has the `prompt`, who sent it when that was not a person typing (`from`, `via`, `widget`, `automation`), the latest 200 `steps` of `step_count` (a recorded opening call carries the `widget` id; each `text` is up to 2,000 characters with its line breaks, until they come to 32 KB from the latest back, then the first line of each), the `answer` in Markdown, `running` or `outcome`, and `began` and `ended`. `cut` marks a prompt or answer over 64 KB. `problem` says why there is no conversation to read; `agent.read` with `last_reply` may still answer |
| `agent.input` | `InputParams` | `InputResult` (3.8): presses `keys` (`api.InputKeys` names, or single characters typed as they are) or types `text` (printable characters only: no newline or control character) in the pane of an agent that waits (`awaiting_approval`, `awaiting_input` or `blocked`, else `1019`), when its screen still has the hash `screen_hash` names (else `1020`, typing nothing). It answers once the screen has stood still for 100 ms, at most a second, with the screen, its colors as escape sequences, the hash the next input names, and whether the input changed it. A screen-followed agent's `state` is read from that screen first, so a wait that follows does not see the answered question. A pane in the multiplexer's copy mode, which would take the keys, is `-32602`. Only a person may call it: an agent's call, one another host forwards for an agent, or one from a command this daemon runs for a hook or automation is `1021`. Every call is in the audit log, a person's too, with the keys it named and only how many characters it typed |
| `agent.mark` | `MarkParams` | `MarkResult` (3.11): the agent as marked, with its `attention`. `action` is `seen` (up to `through`, an `attention.returned_at` the caller showed, never later than now and now when left out), `snooze` (until `until`, after now and within 30 days, else `-32602`), `unsnooze`, `settle`, `unsettle`, `pin` or `unpin`. For `settle`, optional `through` (3.26) must equal the current `attention.returned_at`, else `-32602` without changing marks. Only a person may call it: an agent's call, one another host forwards for an agent, or one from a command this daemon runs for a hook or automation is `1021`. On the host's own socket, a person's `session.switch` marks the agents in the window it shows seen, and their `agent.send` to or `agent.input` for an agent marks it seen as of that moment; a call over the network marks nothing, so such a client marks with `agent.mark` |
| `agent.spawn` | `SpawnParams` | `Spawned`: the agent's id, its session (and the new session's name) and pane, and the send holding its first prompt; `worktree` creates a worktree whose agent pane it gets, or names an existing one; `unique` takes the name, or it with the first free `-N` (3.3); `model` and `effort` tune the agent, as `init.lua`'s `agents` would; an effort is the agent's own word, refused with `-32602` when the model, as its listed models say, or else the agent does not take it (3.7); `labels` (3.39) are the agent's own, added over the labels of the agent that calls, and a label muxsy refuses is `-32602` |
| `agent.restart` | `RestartParams` (3.22): `run`, the exact local run ID | `Restarted`: the new `run` and any hook warnings. Only a person at the owning host's Unix socket may use it. Stops a confirmed idle agent that owns its tmux pane and reopens its saved conversation there; succeeds only after the replacement reports that conversation. The host must support tmux's full-screen buffer format. Does not forward to peers or accept a Session alias. |
| `agent.stopped` | `StoppedParams` (3.38): optional `host`, optional `select` (3.39), a `Selector` | `Stopped`: `agents`, the host's agents with no live run that reported in the last 7 days, newest first, at most 50, and with `select` only those it names; a `select` naming nothing is `-32602`. Each has its durable `id` (`g3`), `kind`, `dir`, the `session` short ID and `session_name` of its latest run, `seen`, when a run last reported, to the minute, and its `initiator` and `labels` (3.39). |
| `agent.resume` | `ResumeParams` (3.38): `agent`, a durable agent ID, qualified on a peer | `Spawned`: a new run on the agent's remembered conversation, in its directory: in a new window of its latest session, or in a new session of that name (the first free `-N`) when the session is gone. Refused while a run has the conversation open, or when the program, its transcript or the directory cannot be resumed. People, agents and automations may call it (3.39; [ADR 0037](adr/0037-agents-may-bring-back-a-stopped-agent.md)). |
| `agent.fork` | `ForkParams` | `Spawned` (3.12): a new agent of `agent`'s kind on a copy of its conversation, on its host, leaving it as it is: in a new worktree called `name`, branched from the line `agent` has checked out, and that worktree's session; with `here`, a new session called `name` in `agent`'s own directory. An empty `name` is `agent`'s session's with `-fork`, or with the first free `-N`; a `name` the repo already has as a line is refused for a worktree, since checking that line out would not start from `agent`'s. `prompt` is the first message, held as `agent.spawn`'s, and `labels` (3.39) are as `agent.spawn`'s. `-32602` when the agent has reported no conversation, its program cannot fork one, or for a worktree its checkout is on no line |
| `agent.kinds` | `AgentKindsParams` | `AgentKinds`: the agents the host can start, and its default: `init.lua`'s `default_agent`, else the first installed (3.3); `options`, per kind, the efforts the agent takes (none when each model says) and `init.lua`'s model and effort for it (3.7); `fixed_model` means the program accepts neither override (3.44) |
| `agent.skills` | `AgentSkillsParams` | `AgentSkills` (3.16): list filesystem skills for a running `agent` (including its host and pane directory), or a `kind` with optional `host` and `dir` (that host's home by default). Each entry has a `name`, optional `description`, and native `insert` text. Lists are cached for one minute per kind and directory; `refresh` re-reads them. No agent is started. |
| `agent.models` | `AgentModelsParams` | `AgentModels`: the models `kind` lists, as its model flag takes them, each with its efforts when the agent says, and when it listed them. The host asks the agent the first time, and again the first time after six hours; an agent that cannot list is code `1001` (3.7) |
| `audit.query` | `AuditFilter` | `[]AuditEntry`, what agents did through the daemon and every `agent.input`, oldest first; a person's entry names no agent. Only local people can read legacy feedback entries. |
| `feedback.submit` | `FeedbackParams`: `text` and optional `tool` (3.36) | `{}`. Save a private Markdown note in the same inbox as `ui.feedback`. The private Unix RPC socket rejects tracked agents and daemon descendants. CLI notes mark the caller as unverified if tracking or process ancestry is unavailable. The MCP socket accepts agent feedback. No network submissions. Returns `1023` if collection is disabled. |
| `feedback.intent` | `ToolIntentParams`: `tool`, `intent`, and optional `failed` (3.36) | `{}`. MCP socket only. Save a Markdown note in `feedback/intent/` with the tool name, intent and outcome. No arguments, results, or errors are copied. Returns `1023` if collection is disabled. |

The daemon knows which agent a call comes from by the calling process's
ancestry, never from what the call says, and records an agent's changes in
its audit log.

An agent's `state` is `working`, `awaiting_approval`, `awaiting_input`,
`settled`, `unknown`, `exited`, or `blocked` (3.8): its screen stood still for
ten seconds in a turn, or showed a dialog between turns, with no report
naming why, as a plugin's dialog does. A turn's block ends when the screen
moves by itself, a block between turns when the dialog is gone, and either on
a report. An asking state makes `agent.wait` answer `needs_input`, holds
sends, and fires `agent.asked`, once per block.

An agent in `session.list` is one run, `a3`, in a pane. Its `identity`
(3.38), such as `g3`, is the durable agent the run belongs to: one
conversation of one program on its host, kept after every run of it ends.
It appears once the run reports a resumable conversation, and
`agent.resume` starts a new run of it.

Protocol 3.49 adds `features` and `resources` to Agent and MCP's
`agent_list`. No features object means an older daemon. Within it, true
means supported by this adapter, not necessarily observed on this run:
`model`, `effort`, `context`, `usage`, `duration`, `compaction`, `failure`,
`conversation_tuning`. Resources are optional, from native reports:

- `context: {at, used, window}` is an estimate in tokens.
- `request: {at, usage?, duration_ms?}` covers one assistant response.
  Usage is `{input, output, cache_read, cache_write}` in tokens.
- `compacted_at` is the last observed completion, not a busy flag.
- `failure` is an allowlisted native code for the current errored outcome.

Timestamps are observation times on the owner. See [resource semantics](domain/agents.md#resource-samples).

Protocol 3.48 adds optional `model` and `effort` on fork and resume.

An agent's optional `activity` (3.49) carries owning-host timestamps
`turn_started`, `last_started`, `last_ended`, `last_activity`, `tool_at`,
`queued_since` and the last observed tool name `last_tool`. Missing boundaries
are omitted. Use `since` for the current state's age, including waits for
input. Queue age starts at the oldest queued or held Send's creation.

An agent's optional `model` and `effort` (3.49) are the last selection
reported by the program for this run, not launch arguments or a claim
about the model that served a request. Either can be absent. A different
model clears the prior effort unless the report supplies one. The owning
host sets `selection_since` (RFC 3339) when this combination first appears;
repeated observations don't advance it. These fields travel with the agent
in lists, events and mark results. A selection change alone leaves the
state's `since` and `source` alone. Older peers and agents that haven't
reported a selection omit the fields.

An agent's `initiator` (3.39) is who started it: `{"kind": "person"}`;
`{"kind": "agent", "id": "g4"}`, by the starting agent's identity, or its run
(`a9`) before it has one, qualified with its host when another host's;
`{"kind": "automation", "id": "mac/nightly"}`; or `{"kind": "peer", "id":
"supermicro"}` for a call a paired host forwarded without naming an agent. A
command muxsy runs for a hook or an automation is an automation with no id.
The daemon finds it as it finds a call's sender, never from what the call
says. An agent's `labels` (3.39) are `key=value` tags set when it is spawned
or forked: a key is `a`–`z` then up to 31 of `a`–`z`, `0`–`9`, `_`, `.` and
`-`, a value at most 64 bytes with no control characters, at most 16 labels.
An agent that spawns or forks another passes its labels on, the new agent's
own winning on the same key. The identity keeps the initiator and labels of
the run that first reported its conversation, so a resumed run has them too.

A `Selector` (3.39) names a set of agents: `agents`, runs or identities;
`labels`, every one of which must match; and `initiator`, an initiator's id,
or `person`. A field left out matches every agent; a selector with none set is
refused. `agent.stopped` takes one; clients filter `session.list` with the
same rules (`api.Selector.Matches`).

An agent's `attention` (3.11) is what it needs from a person, and rides on
the agent in `session.list`, in `list.changed` and in a peer's `host.changed`;
a peer older than 3.11 sends none. Its `status` is one of:

| `status` | the agent |
| --- | --- |
| `needs_you` | asks, or its last turn errored and has not been seen |
| `unread` | came to rest after a turn that ended `ok`, or exited, since it was seen; every such turn counts, whoever started it, and an aborted turn does not |
| `working` | works, or muxsy started it and it has not reported |
| `idle` | has nothing to look at |
| `snoozed` | is hidden until `snoozed_until`, unless it asks or fails again after the snooze began |
| `settled` | is hidden until it next changes state; an agent that asks is never settled |

`reason` says why an agent is `needs_you` or `unread`: `asking`, `failed`,
`finished` or `exited`. `returned_at` is when the agent last changed state,
which sorts an inbox, and `seen_at`, `settled_at`, `snoozed_until` and
`pinned` are the marks `agent.mark` sets. They live as long as the agent's
record does: a new session in its pane, a closed pane, or a restore that
starts it again begins unmarked. Attention holds statuses and times, never a
duration, so a list event fires when something happens: a snooze ending is
noticed by the daemon's next poll. A client shows what an agent said with
`agent.read` and `last_reply`. [ADR 0025](adr/0025-attention-is-derived-from-the-agent-and-a-persons-marks-live-on-it.md),
[0026](adr/0026-attention-rides-on-the-agent-list.md) and
[0027](adr/0027-only-a-person-marks-an-agent.md) give the reasons.

### Repos and worktrees

| Method | Params | Result |
| --- | --- | --- |
| `repo.list` | `RepoListParams` | `Repos`: the repos `init.lua`'s `repos` names, by name: its `dirs`, and the main checkouts holding a `.muxsy.lua` one or two levels under its `roots` |
| `repo.status` | `RepoParams` | `Repo`, with its file's content and the content last trusted |
| `repo.trust` | `RepoTrustParams` | `Repo`; trusts the file only while it still hashes to `hash`, what the user was shown |
| `repo.open` | `RepoOpenParams` (3.17): `dir`, `name`, `source` (`line` (bare names prefer local ones; `origin/name` fetches the current remote tip) or `review`, a label or address the repo's review host reads, such as a pull request's number), optional `host`, `agent`, `prompt`, `model` and `effort` | `RepoOpened`: the session, `path`, `line` and `reused`; makes an isolated worktree when there is no matching checkout; a reused PR checkout must be at the fetched PR head |
| `worktree.list` | `WorktreeListParams` | `Worktrees` |
| `worktree.create` | `WorktreeCreateParams` | `WorktreeCreated`: the worktree and its session; `start` sets one of `new`, `existing`, `remote`, `review` (`review`, as in `repo.open`, and an optional `line`) and `derive`. `derive` (3.17) takes `line` and `source` (as in `repo.open`), refuses existing branches and starts without upstream tracking; `agent`'s `model` and `effort` as `agent.spawn`'s (3.7). `open_if_exists` reopens a worktree of the same name only on the line asked for; on another it is refused with 1013 |
| `worktree.remove` | `WorktreeRemoveParams` | `WorktreeRemoved`; a refused removal is code `1014` |
| `worktree.merge` | `WorktreeMergeParams` | `WorktreeMerged`; a squash needs `message`; a worktree from a remote branch source needs an explicit local `into` target |
| `worktree.adopt` | `WorktreeAdoptParams` | `Worktrees`, the ones adopted |
| `worktree.prune` | `WorktreePruneParams` | `WorktreePruned`: the worktrees whose line's upstream was deleted, removed or kept |
| `worktree.setup` | `WorktreeSetupParams` | `WorktreeSetup`: the commands for the caller to run in the worktree, which is `setting_up` until `worktree.setup_done` |
| `worktree.setup_done` | `WorktreeSetupDoneParams` | `{}`; `failure` leaves the worktree `setup_failed` |

A worktree's `state` is `creating`, `setting_up`, `ready`, `setup_failed`,
`merging`, `removing` or `kept`; there is no event for it yet, so a client
that waits on one polls `worktree.list`.

### Automations (3.5)

An automation runs on the one host it names, on a schedule or on that host's
agents' events, and either runs a Lua program or prompts a session's agent.
Its address is `host/name`. `init.lua`'s `automations` and those added here
share one namespace per host; a name `init.lua` takes later pauses the added
one as `shadowed`.

| Method | Params | Result |
| --- | --- | --- |
| `automation.add` | `AutomationAddParams` | `Automation`; `automation.run` is Lua source, the body of `function(occ, muxsy)`, refused with `-32602` and its line when it does not compile. An agent adding one is recorded as its `creator`, with its kind and session; an add another host's daemon forwards records its pairing, and may not name an agent of this host. `target.continue_conversation` (3.38), with `target.session` only, keeps one agent identity across runs and resumes it when stopped. `close_after` (5.2), a duration refused with `target.session`, closes each session a run creates on that host once its agent has finished successfully and stayed idle that long |
| `automation.update` (6.2) | `AutomationUpdateParams`: automation address, `expected_revision`, `changes` containing `prompt` or `run` of the same action kind and/or `expect` (empty clears) | Updated runtime `Automation` for future runs. Code 1015 for stale or shadowed, 1018 for config. |
| `automation.report` (6.2) | `AutomationReportParams`: `state` (done or blocked), `summary` (1–512 bytes), optional `ref` (256 bytes) | `AutomationReport` stamped with the matched `send`, agent and time. Local tracked automation turn only (1024 otherwise). An identical repeat returns the original. Only blocked to done may replace it. |
| `automation.remove` | `AutomationParams` | `{}`; one `init.lua` defines is code `1018` |
| `automation.set` | `AutomationSetParams` | `Automation`; `paused` pauses it, else resumes it from any pause but `shadowed`, starting its cap and failure count afresh |
| `automation.run` | `AutomationParams` | `AutomationRun` as it began: skipped, with its reason, when the automation is paused, its previous run is still running, its previous prompt is still queued, or it is at its cap; else running, its program going on after the call returns |
| `automation.list` | `AutomationListParams` | `AutomationList`: every host's, unless `local`; a host that could not be asked is a warning |
| `automation.runs` | `AutomationRunsParams` | `AutomationRuns`: newest last. `view` (6.2) defaults to `recent` (20 latest); `work` omits idle skips and retains up to 20 finished and 20 unresolved work records. Optional `limit` narrows the result. `work_overflow` warns about lost unresolved history. |

A run's `outcome` is `done`, `skipped`, `failed` or `interrupted` (the daemon
stopped during it; never run again). A paused automation's `pause` is `user`,
`cap` (it acted `cap` times within an hour; runs the policy skipped do not count), `shadowed` or `failing` (three
failed runs in a row).

In 6.2, `AutomationSpec.expect` describes the intended result (1024 bytes).
Local prompts include it and ask for a report. Definitions expose `time_zone`,
`setup_notes`, and for runtime jobs `revision` and the latest `editor` if edited.
Run snapshots retain `expect` and `revision`. Calls with a send expose
`work` (phase, agent, started, ended and observed_wait when known)
and optional `report` (a worker claim, not independent verification).
Phases: queued, working, waiting_input, waiting_approval, blocked, ended,
delivery_failed, remote or unknown. A remote handoff identifies a peer send;
the owning daemon cannot observe its turn or accept a report for it.
Neither field changes scheduling or close_after. The action log records the
matched send and report state, not the summary or reference.
The daemon checks the caller's active local submission, not a supplied run ID.
References are inert text. Never include secrets.

Protocol 3.50 adds optional `agent_work` to an `AutomationRun`, including
`last_run`. Its `duration_ms` sums the observed turn spans for the run's
sends. Optional `tokens` gives `input` and `output` across those turns,
excluding separately reported cache reads and writes. Zero is a measurement.
No sends, an unmatched send or a missing boundary leaves out `agent_work`;
incomplete usage leaves out only `tokens`. The host can report
`automation.changed` after the program returns as turns finish. This does
not change the run's outcome, `started` or `ended`.

Protocol 4.1 adds optional `dismissible` to a `Send`, and lets
`agent.unsend` dismiss an `indeterminate` one. An older owning host refuses
that call and reports no Send as dismissible.

### Session metadata

`Session.metadata` is what the lookups found, each field left out when it is not
known:

- `project` and `line`, the branch checked out.
- `review`: where others read the line's work. `id` is its host's own; show
  `label` (`#42`) and `noun` (**pull request**). `state` is `draft`, `open`,
  `merged` or `closed`; `base` the line it joins; `verdict` `needed`, `approved`
  or `changes-requested`; `checks` `pending`, `passing` or `failing`, with the
  names of the `failing` ones; and `comments` how many are open. `stack` has its
  `position`, `total`, the `root` review's ID, and a `label` and `url` for the
  ones `below` and `above`. A host that lacks a fact leaves it out.
- `work`: what the checkout holds that others may not have. `uncommitted` counts
  edited and new files, `ahead` the commits no remote has, and `behind` those of
  `base` that the line lacks. A count of none is left out, as is one that is not
  known, so its absence does not say that everything is published.

`session.enrich` answers with the metadata known by then. The daemon reads `work`
after it, and sends it in the next list.

### Facets (4.2)

A facet is a key with values that a list is filtered and grouped by. Each
`Session` and `Agent` carries `facets`, a map from key to values, and a
`Session` its `labels`. `SessionList.facets` defines the built-in ones,
`category`, `host`, `repo`, `state`, `kind` and `only-here` (work only the
session's checkout has), in the order to offer them; any other key is a label.

A client gives a session row its agents' values beside its own, and an agent
row its session's. It reads a row's values through the definition: an empty
string stands for `default`; with `other` set the facet is closed, so a value
not in `values` (ignoring case) counts as `other`; a row without the key has
no value, titled `none`. `names` titles values such as `needs_you`. Values
sort as `values` lists them, then `other`, then alphabetically, with none last.
A session sends `category` even when empty; an agent sends none of its own.

### Restoring a host's sessions (3.9)

A daemon saves its host's layout as the multiplexer changes, and pins the last
run's when the multiplexer restarts ([ADR 0021](adr/0021-layouts-are-saved-in-their-own-file-and-the-last-boots-is-pinned.md)).
Both methods run on the host `host` names, else the daemon's own. Only a
person may request either. Since 3.47 the daemon refuses automated callers
before routing and checks the `from` agent a paired daemon forwards (`1021`).

| Method | Params | Result |
| --- | --- | --- |
| `restore.run` | `RestoreRunParams` | `RestoreReport`: rebuilds the sessions of the pinned layout that are not live ([ADR 0022](adr/0022-restore-is-a-command-and-starts-only-what-initlua-lists.md)). A saved session whose name is live is `skipped`, left as it is; one that cannot be made is `failed`, and killed if half made. `started` lists the programs and agents started again, an agent with its new id; `fallbacks` the panes left as a shell though listed, with why. With `layout_only` (3.23), all panes start as shells, even allowlisted ones. With `dry_run` it reports the selected mode without rebuilding sessions. No pinned layout is `1022` |
| `restore.discard` | `RestoreDiscardParams` | `{}`; removes the pinned layout, and none pinned is not an error |

### Checking a host (3.6)

| Method | Params | Result |
| --- | --- | --- |
| `host.check` | `HostCheckParams` | `HostCheck`: a `HostReport` per host, the called daemon's first, unless `local`. A report has the host's `version` and `protocol`, and its `checks`: each an `area` (`host`, `daemon`, `config`, `agent`, `worktree` or, from 3.13, `multiplexer`: the one watched, and linked hosts whose sessions cannot open from here), a `subject`, a `status` of `ok`, `warn` or `fail`, a `summary` and, for a problem, a `fix`. A host that could not be checked has no `version`, and one failing `host` check saying why |

A daemon checks its own setup: whether a command started it on demand,
`init.lua` and the repos' `.muxsy.lua` files, each installed agent's adapter,
MCP registration and settings, and worktrees whose setup failed, stopped with
no session left to run it, or a removal kept, and names hosts in `hosts` it
cannot link to. It asks its peers at once, waiting for a link still making its
first connection. Comparing builds is the client's job: `muxsy doctor` holds
every report's `version` to its own.

### Pairing

| Method | Params | Result |
| --- | --- | --- |
| `pair.create` | `PairCreateParams` | `PairCode`, single use, for the client named in `label` with an explicit `kind` of `browser` or `peer`; local socket only |
| `pair.list` | none | `[]Pairing` |
| `pair.revoke` | `PairRevokeParams` | `Pairing`; its open connections close at once |

### Between daemons

A daemon calls these on another host's daemon; a client has no use for them.

| Method | Params | Result |
| --- | --- | --- |
| `session.checkout` | `SessionCheckoutParams` | `SessionCheckoutResult`: the source-control state of a session's first pane, and the answers kept for it |
| `session.cache` | `SessionCacheParams` | `{}`; keeps a looked-up `project` or `review` for a session |
| `client.register` | `ClientRegisterParams` | `ClientRegisterResult`: the session a new host window's client attaches to |
| `client.switch` | `ClientSwitchParams` | `{}`; shows a session in a host window, at `window` when given (3.4) |

## Terminals

The encrypted `terminal` operation streams one pane of the host
whose daemon answers, as the browser client's live terminal does (3.15). With
`host` it streams a pane of a linked host through that daemon (4.3). Send `host`
only when that host's `HostState` has `terminals`: an older daemon ignores the
field and opens its own pane of the same id. `local` and the daemon's own name
mean the daemon asked.

The answer is `404` for a pane the host does not list or a host the daemon does
not link to, `501` when the host cannot stream (`terminals` is false in the hello
or its `HostState`), `502` when the link to it is down, and `429` past 8 open
terminals for one browser, on all hosts together. A peer may open 64, and gets
`403` if it sends `host`: a stream passes through one daemon at most.

The stream is no client of the multiplexer, and switching never moves it. The
pane is drawn at its own size, so a reader scales its font or scrolls, until a
`fit` sizes it: tmux pins the pane's window at the size that gives the pane
`cols` and `rows`, which every client of the window sees, until a `fit` without
them or the stream's end gives the size back; while several streams fit one
window, the last to let go gives it back. A fit tmux has not yet answered when
the size is given back is dropped. Rex applies a fit only while no app owns the
pane.

| Message | From | Holds |
| --- | --- | --- |
| text `{"type":"size","cols":120,"rows":40}` | daemon | the pane's size from here on; the whole screen follows it |
| binary | daemon | the pane's bytes as its program printed them. After a `size` they start with escape sequences that reset the terminal and draw the screen, scrollback, cursor and modes |
| text `{"type":"end","reason":"..."}` | daemon | the stream ended; no reason when the pane closed. The socket closes after it. A socket that closes without it says nothing of the pane, which a client may open again |
| binary | client | keys, typed into the pane as its terminal's keyboard sends them |
| text `{"type":"redraw"}` | client | asks for the size and screen again |
| text `{"type":"alive"}` | linked daemon | sent every 15 seconds to the owner of a pane it streams for a browser (4.3). The owner ends a peer's stream after a minute without a message |
| text `{"type":"fit","cols":98,"rows":37}` | client | sizes the pane while the client types, up to 500 by 200; `{"type":"fit"}` gives the size back |

A reader that falls more than 1 MiB behind loses the output it had not read and
gets the screen drawn again; a screen itself is never dropped, however large. A client that answers the program's queries to
its terminal, as a terminal emulator does, must not send those answers: the
pane's own terminal answers them. Opening and closing a terminal are in the
audit log (`terminal.open`, `terminal.close`, with the pairing's label), and
revoking a pairing closes its terminals. A linked host's pane is in both hosts'
logs: the owner names the host that asked, which names the browser and logs the
pane as `host/pane`.

## Events

`plugin.signal` (6.0) carries `plugin` and `signal`. It is a hint to refresh via an operation, not durable plugin state.

`events.subscribe` answers with where the subscriber starts: `list`, the whole
`SessionList` after event `seq`, or `events`, the ones it missed. Each later
change arrives as an `events.event` notification carrying one numbered
`Event`:

| Type | Carries |
| --- | --- |
| `session.added`, `session.changed` | the session |
| `session.removed` | the session's `host` and `short_id` only |
| `list.changed` | the list's own fields, rows left out: categories, warnings and this host's agents |
| `host.changed` | another host's link state and its agents |
| `host.removed` | a host no longer linked, whose rows and agents go |
| `automation.changed` (3.7) | only the `host` whose automations changed: added, removed, paused, resumed, run, measured or reconfigured. It changes nothing in the list; a client lists the automations again. A daemon passes on its peers' as relayed events, and a client lists them again too when a host's link comes back, since notices sent while it was down are not resent |

A subscriber that loses its connection subscribes again with the last `seq`
and the `generation` it was given; the daemon resumes from there across its
last 1024 events if the replay fits in one message. Otherwise it sends
the whole list. A subscriber that falls more
than 256 events behind is disconnected and resumes the same way. `apiclient.Mirror` folds events into a
current `SessionList`.
