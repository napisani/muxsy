# Future test coverage

This is muxsy's working backlog of candidate tests. Start with the promise at risk, not a target test count. The highest-cost failures are in core logic: losing a checkout, sending to the wrong agent, replaying stale state or claiming a write succeeded when it did not. Prefer improving an existing test when it can expose the failure.

Use the stable IDs below in implementation work. Each row is open unless it names landed evidence. **Add** means the proposed angle is new, not that the feature is untested. **Extend** means a fuzz target, model, guard or fixture already covers part of the promise. **Decision** means agree on the expected behavior first. When a slice lands, record its named test, fixture or model and repeatable command beside the ID; leave any untested cases explicit. Close a row as unnecessary if an existing check already catches the fault.

Read [the harness guide](architecture/testing.md), [verification status and limits](../verification/README.md), [registered checks](../verification/cases), and [client parity](client-parity.md) before choosing a slice. Paths in the tables are relative to the muxsy project root.

## First pilot batch

Run from `pub/muxsy`. These slices have executable evidence; the broader
backlog rows remain open where they name other risks.

| Strategy / IDs | Evidence | Reproduce |
|---|---|---|
| Git fuzz (C11) | `FuzzTrackedPatchOwnership` checks exact paths and bodies, a type change before another file, and missing sections/separators. Found and fixed acceptance of one metadata record with no patch. | `go test ./internal/vcs/git -fuzz '^FuzzTrackedPatchOwnership$' -fuzztime 5s` |
| Go property (B8) | `TestSkillHistoriesStayInTheirScope` compares interleaved reads, failures, forced refreshes and expiry in four overlapping scopes with a per-scope ledger. Concurrency is covered separately by the existing older-scan guard. | `go test ./internal/agents -run TestSkillHistoriesStayInTheirScope -count=1` |
| Web property (R1/A5) | The fast-check history in `mirror.history.test.ts` compares replay and snapshot checkpoints against independent host/ID rows and checks retained snapshots. | `cd web && bun run test api/mirror.history.test.ts` |
| Browser integration (R1) | `TestExternalWebClientKeepsTheOtherHostsSameID` establishes the collision via the real daemon, then removes only the remote session and checks the external board. The adjacent restart test covers reconnect. | `cd e2e && go test -count=1 -v ./web -run TestExternalWebClient` (Docker and Chromium) |
| Terminal model (R5) | [TerminalFit](../verification/terminal-fit/README.md) explores late facts, release and disconnect. A deterministic Go guard delivers the stale reply; a two-stream tmux test reads the actual window option. | `sh verification/verify.sh terminal-fit` |
| Mutation (A5/R7) | `TestReplayedRemovalCannotDeleteTheSnapshotRow` rejects an equal-sequence removal; the existing backwards-range diff test rejects an excerpt taken from the other side. The script checks each assertion between green runs, using scratch files. | `make test-mutations` |

## Bug ledger

Count distinct production defects, once each. A patch counts after the
regression failed on the old code and passed on the fix. A deliberately
broken implementation, a failed test setup, and an unresolved policy are
not bugs. **Found: 17. Patched and regression-tested: 17.** The initial batch found one,
the first follow-up thirteen, and the cross-step tests three.

| # | ID | Reproduced failure | Regression |
|---|---|---|---|
| 1 | C11 | One raw Git record without a patch appeared to be a valid empty diff. | `FuzzTrackedPatchOwnership` |
| 2 | C8 | Removal deleted a checkout containing the only copy of an untracked file when Git was configured to hide untracked files. | `TestUntrackedWorkIsKeptEvenWhenGitStatusHidesIt` |
| 3 | T3 | A late picker preview appeared on a replacement session with the same tmux ID but a new muxsy short ID. | `TestALatePreviewDoesNotBelongToAReplacementWithTheSameMuxID` |
| 4 | R4 | Sticky Ctrl turned non-ASCII text such as `ß` into a terminal control byte. | `components/Terminal/keys.test.ts` |
| 5 | C7 | Merge with rebase reported success after the source checkout switched branches. It rebased a different branch than the one it merged. | `TestRebaseWillNotRewriteADifferentBranchInTheManagedCheckout` |
| 6 | C6 | Reopen accepted the recorded branch even though the checkout was on a different branch. | `TestReopeningAManagedWorktreeChecksItsCurrentLine` |
| 7 | C4/T3 | The picker applied the old session's PR metadata and lookup status to a replacement, both from cache and from a late completion. | `TestAReplacementSessionNeverInheritsTheOldRowsPR` |
| 8 | A10 | Cutting an audit detail at the byte limit split a UTF-8 character and stored invalid text. | `TestBoundedDetailKeepsOnlyWholeCharacters` |
| 9 | R3 | An incomplete percent escape in a pasted route threw before the page could render. | `app/route.test.ts` |
| 10 | R2/T5 | A return just after a settle in the same millisecond offered “Unsettle” in the browser while the picker correctly offered “Settle.” | Shared `marks.json`: “a newer turn within the same millisecond” |
| 11 | B10 | Enough skipped occurrences evicted the still-running program's record. It could no longer finish, and subsequent runs stayed blocked. | `TestAStillRunningProgramCanFinishAfterItsHistoryFillsWithSkips` |
| 12 | B11 | A program that caught its skip could still deliver a prompt. The run was recorded as skipped despite the side effect. | `TestSkipEndsTheRunAsSkippedEvenWhenCaught` checks the recipient as well as the result. |
| 13 | R8 | Removing an automation and navigating to a different host's automation before the reply closed the new detail. | `AutomationDetail.test.tsx` |
| 14 | A5 | Removing a peer changed the agents and host states in the initial Go subscription snapshot and in a list already returned to the caller. | `TestRemovingAPeerDoesNotRewriteAnEarlierMirrorSnapshot` |
| 15 | B9 | On spring-forward Sunday a weekly 02:30 schedule returned 01:30. | `TestDailySkipsAMissingClockAndRunsOnceAtARepeatedClock` also checks a repeated time without choosing either offset. |
| 16 | R5 | A delayed unset on one control connection removed the manual fit already applied by another. | `TestADelayedReleaseCannotUndoAnotherConnectionsFit` gates one real tmux command queue and reads the window option after both drain. |
| 17 | B2/B7 | A retired launch's stop report for the same native conversation ended its replacement's turn. | `TestARetiredRunsReportCannotEndItsReplacementsTurn` checks the turn, wait and automation change feed. |

## Cross-step evidence after checkpoint `434688ca`

| Risk | Test and limit |
|---|---|
| C6–C8: interrupted cleanup | `TestAnInterruptedRemovalPreservesTheLineAndAnyLiveWorktree` now writes to a tracked file while the daemon is down. Recovery and explicit retry must preserve the exact bytes and Git tip. The sibling cases cover a new tmux session and clean completion. This interrupts teardown, not every Git operation. |
| A9/B3/B4/B10: uncertain sends | `TestAnInterruptedAutomationNeverRetypesOrConfirmsItsUncertainSend` starts at a persisted mid-submit crash boundary, with or without the paste. Generated histories reopen SQLite, wake delivery, report unrelated turns and resume the original wait. Inspect the pane log, send, wait and interrupted automation. The boundary is seeded; this is not a power-loss test. |
| A5/A6/R1: peer churn | `TestAReconnectingPeerCannotReplaceItsNeighborsRows` compares a subscriber with direct lists on three daemons through unlink, rename and relink, including a replay and a retained snapshot. It uses in-process peer transport, not an arbitrary packet schedule. |
| T3/R6/R7: draft ownership | `TestWebSendsOnlyTheSelectedAgentsAnnotatedDraft` switches between Claude and Pi, checks the exact annotated Claude transcript and the other agent's independent draft and reply. `Drafts.test.tsx` rejects an in-flight send after switching hosts with the same agent ID. |
| R5: window command order | [WindowCommands](../verification/terminal-fit/README.md) separates issuance from application. The real tmux regression reproduces the delayed unset, not command failure or daemon death. |
| A3/A11/R9: stale policy | `TestAnotherHostsReposAndWorktreesAreItsDaemons` observes worktree capability before and after the owner restarts with it disabled. A removal chosen under the old advertisement gets a disabled error; the owner's checkout tip and tmux session survive. |

## Follow-up evidence

Run from `pub/muxsy`. Each entry covers the named risk, not its entire subsystem.

| IDs | Boundary and observation | Reproduce |
|---|---|---|
| C6/C7/C8 | Sandbox CLI/API and real Git: wrong-line reopen and rebase refuse without switching; untracked data and its session survive removal. | `cd e2e && go test ./worktrees -run 'Test(ReopeningAManaged|RebaseWillNotRewrite|UntrackedWorkIsKept)' -count=1` |
| A9/B3 | A real SQLite transaction gets through the delivery writes but cannot save the agent counter. Both repositories still return the original rows and counters. | `go test ./internal/store/sqlite -run TestAFailedAgentSaveRollsBack -count=1` |
| B2/B7 | Restart confirmation checks the run ID, conversation and kind, even when the pane matches. The adjacent dead-root guard checks admission of a late report. Reports carrying an older managed launch ID are now ignored; an untagged report is not proof of a retired launch. | `go test ./internal/daemon -run 'Test(OnlyTheExpectedReplacement|ARetiredPanesDeadRoot)' -count=1` |
| T3 | Deliver an old preview after a fresh list replaces its session, then read and display the new session's preview. | `go test ./internal/ui/picker/core -run TestALatePreview -count=1` |
| R4/R7 | Check non-ASCII Ctrl pass-through and compare backwards diff selections with slices of independently generated source text, after parsing the patch. | `cd web && bun run test components/Terminal/keys.test.ts model/source/diffSelection.test.ts` |
| A1/R9 | A single browser socket issues two config reads; reverse the replies and check each caller's value. | `cd web && bun run test api/daemonStore.test.ts` |
| R10 | Create on a chosen peer through the browser; verify the resulting route, the actual remote tmux session and its absence locally. | `cd e2e && go test ./web -run TestBrowserCreatesOnlyOnTheSelectedHost -count=1` |
| B1 | Read each prefix of an incomplete transcript record: the last complete reply survives until the tool-call-and-answer record is complete. | `go test ./internal/agents -run TestAnIncompleteTranscript -count=1` |
| C4/T3 | Finish the PR lookup before or after replacing the session with the same tmux ID. Neither the old PR nor its cached lookup status follows the replacement. | `go test ./internal/ui/picker/core -run TestAReplacementSession -count=1` |
| A10 | Truncate at every byte boundary inside two-, three- and four-byte characters. Inspect the exact stored detail before JSON can replace invalid bytes. | `go test ./internal/audit` |
| R2/T5/R3 | Both clients choose the same mark for sub-millisecond timestamps. An invalid route escape leaves no selected target. | `go test ./internal/ui/picker/core -run TestAMarkIsUndone && (cd web && bun run test model/marks.test.ts app/route.test.ts)` |

| A2/C1 | Rename local sessions, reuse the old name, and resolve a peer/local short-ID collision in either listing order. Identity follows the local session, not its old name or the peer. | `go test ./internal/daemon -run 'TestShortIDsSurvive|TestPeerIDsAndNames'` |
| A3/T6 | Restricted MCP connections cannot change the session even by direct RPC; the local CLI can. Read the session between calls to distinguish refusal from an error after a write. | `cd e2e && go test ./mcp -run TestMCPPolicyRestricts` |
| A4 | Revoke one of two live peer pairings. Its connection stops answering and its token cannot reconnect; the other connection still works. | `go test ./internal/daemon -run TestRevokingAPairingClosesItsConnections` |
| A5 | A caller retaining the original subscription or a published mirror snapshot still sees both peers and their agents after a removal. | `go test ./api/apiclient -run TestRemovingAPeerDoesNotRewrite` |
| A6 | Stop a peer daemon and rename a real tmux session while it is down. After reconnect, require its old short ID, its new name, and no extra row. | `cd e2e && go test ./hosts -run TestAHostWhoseDaemonStops -count=1` (Docker + SSH) |
| A7 | Switch away while the old session is parked. Both operations complete, and the backend client and SQLite record agree on the new target. | `go test -race ./internal/daemon -run TestSwitchingAwayDuringParking -count=10` |
| A8 | With notifications absent, a subscriber sees the **same host and short ID** added and removed by the fallback poll. | `go test ./internal/daemon -run TestThePollCatches` |
| A11 | Fill the settings quota, update a key, delete another, reuse the freed slot, and observe that another UI's identically named key is unchanged. | `go test ./internal/daemon -run TestAClientHasAtMost64` |
| B4 | Pending immediately before a representable SQLite deadline, timed out exactly on it. The store's clock unit is milliseconds; this does not promise a nanosecond-accurate round trip. | `go test ./internal/daemon -run TestANewWaitAnswers` |
| B5/B6/R6 | Literal Unicode reaches the awaiting pane unchanged; the audit records characters, not bytes or the secret. Retain the existing concurrent-input mark guard and the browser tests of a literal answer with an annotation pending and a draft surviving pairing. | `go test ./internal/daemon -run 'TestAnInputAnswersAWaitingAgent|TestAnInputDoesNotMarkSeen' && (cd e2e && go test ./web -run 'TestWebAnswersLiterally|TestWebKeepsAnUnsent')` |
| B9 | Interval schedules retain their elapsed-time phase after missed occurrences across both DST transitions. Daily clocks use the separate skip/no-duplicate contract above. | `go test ./internal/automations -run TestAnIntervalKeepsItsPhase` |
| B10/B11 | Finish a long run after 31 newer skips; admit the next run. A caught Lua skip must deliver nothing. | `go test ./internal/automations/... -run 'TestAStillRunningProgram|TestSkipEndsTheRun'` |
| C2/T1/T6 | Cancel a removal at the PTY, verify the session in tmux, then confirm it. From the CLI, assert the configured refusal reason and survival, then clear the block and remove it. | `cd e2e && go test ./picker ./cli -run 'TestRemovingASessionKillsIt|TestScripts/session'` |
| C3 | Reconstruct the same nested pane regions under all six enumeration orders, with and without borders. | `go test ./internal/mux -run TestANestedLayout` |
| C5 | The same repo config bytes copied to another root do not bring the first root's trust with them. | `go test ./internal/repoconfig -run TestTrustDoesNotFollow` |
| C9/C10 | On a fresh tmux boot, dry-run a restore with a real recorded agent conversation. Verify no session/agent launch, the pin still contains the session, then restore it for real. | `cd e2e && go test ./restore -run TestAListedAgentResumesItsConversation` |
| T2 | Re-sort when the selected local row's mux ID also exists on a peer. Selection retains both host and ID. | `go test ./internal/ui/picker -run TestCtrlSCyclesSort` |
| T4/R10 | Submit a picker fork using the completed skill and check the replies in both sessions. Both clients show fork-PR instructions and start Pi with the chosen model and effort, observed at the executable. | `cd e2e && go test ./picker ./web -run 'TestPickerCompletesSkills|Test(PickerShowsForkReviewInstructions|BrowserShowsHowToSetUpAFork)|TestAPromptStartsTheDefaultAgent'` |
| R8 | Finish a confirmed removal after navigating to the other host's automation of the same name. Check the request address and the resulting URL. | `cd web && bun run test pages/automations/AutomationDetail/AutomationDetail.test.tsx` |

The initial inventory exercises a named risk for each of the 49 IDs. The rows below are candidate extensions, not 49 exhaustively verified subsystems.

## Other priority slices

| Order | Slice | Why this one | First acceptance check |
|---|---|---|---|
| **1** | Browser event mirror + reconnect | A stale list looks plausible. Existing picker models, the daemon event fixture and browser reconnect tests supply a baseline; none alone checks arbitrary multi-host histories in the browser. | Two hosts reuse an ID; one disconnects, restarts or disappears. The browser ends on the authoritative list, and an old snapshot is unchanged. |
| **2** | Changes and annotation anchors | Wrong line, side or recipient is worse than an obvious error. Cheap pure functions plus existing Git and browser examples let us separate parser errors from anchoring errors. | Generate old/new lines, derive a patch, select a range backwards: the excerpt must equal the chosen side of the original text. A literal dialog answer must not send a pending annotation. |
| **3** | Terminal fit ownership | The bounded model covers two readers, not arbitrary window geometry. A single-client happy path cannot cover a delayed fit arriving after release. | Two streams fit, then release out of order. The surviving owner is respected and the original size returns after the last release. Replay on the backend that supports that contract. |
| **4** | Agent replacement, restart and stale reports | A person addresses one run while a pane can outlive it. The tracker model covers stale observations; replacement by a different run is a separate question. | A delayed report from the old run cannot silently complete a restart for the replacement. Record any unresolved old-report policy before treating it as a failure. |
| **5** | Picker task completion + browser draft ownership | Replies, skill lookups, previews and Git reads can finish after selection changes. The picker already has a reply model; the web also has persistent annotation drafts. | Select A, start a read, select B, finish A’s read. Neither B’s display nor a send addressed to B acquires A’s content. |
| **6** | Capability/config matrix and last-good reload | Capabilities are decided by the host that acts. Startup policy, live client config, remembered settings and remote policy have different lifetimes. A few happy-path configs won’t cover their combinations. | A bad live reload retains the previous working config; a client preference never grants an unavailable operation; a remote action follows the owning host’s policy. |

## Coverage by subsystem

**F** = fuzz inputs; **P** = check a property across generated valid inputs; **M** = compare action sequences to a model, or use bounded formal checking when order matters. Use rapid for generated Go properties and native Go fuzzing for coverage-guided input exploration. Keep deterministic Go examples and small finite tables. The [mutation candidates](#mutation-candidates) audit whether those tests notice specific wrong answers.

### A. Daemon, API, hosts and storage

| ID | Behavior and suggested check | Strategy / status |
|---|---|---|
| A1 | Protocol versions, hello, capabilities, JSON-RPC decoding, optional fields and structured errors. Generate requests/results at documented version boundaries; Go and TS must agree on valid wire values. Out-of-order replies must settle the matching caller. | F/P; M for pending calls · Add |
| A2 | Address and owner resolution: local versus qualified host, session name/short ID, pane, agent, run, wait; distinguish missing, ambiguous, renamed and unreachable. Generated collisions must not select another entity. | P · Add |
| A3 | Capability policy, listener modes and configured browser clients. Generate local/browser/peer caller × owning-host policy × operation. Check advertised availability, host-side result and absence of unintended state change; include named client mount paths, bundled assets and client configuration. | P · Add; retain fixed policy tests |
| A4 | Pairing, ticket expiry/use, revocation and open RPC/terminal streams. A pairing kind and a point in time determine the permitted outcome; connections must not survive revocation. | M/P · Extend pairing |
| A5 | Hub, ring, diff and mirror: include subscription during publication, wrap, slow-reader disconnect, own-only filtering, events from peers, and a new daemon generation. Compare reconstructed state with a fresh snapshot. | P/M · Extend mirror fuzz and exhaustive cursor checks |
| A6 | Relay: two peers with overlapping IDs, peer restart, stale rows, config removing a peer, reconnect/backoff and target change. No duplication, cross-host deletion or second-hop reflection. | M/P · Add; peer-restart resume is a named gap |
| A7 | Host windows, viewer identity, attach/switch, parking, dead viewers and removal. Interleave switching with parking and the final close; retain backend-specific behavior and SSH/mosh choice. | M · Add; viewer-switch race is a named gap |
| A8 | Daemon ensure/start lock, private paths, change notifications, fallback poll, debounce, backend boot/watch replacement, shutdown/drain and restart. Test eventual refresh under a stable environment, not exact wall-clock timing. | M/P · Add |
| A9 | SQLite open, app/version checks, migrations, backup/reset, counters, whole-value saves, read snapshots, pruning and rollback on write failure. Compare reopen with a simple ledger; keep delivery plus agent baseline atomic. | P/M · Extend short-ID fuzz; add repository history tests |
| A10 | Audit, logging and doctor: generate actor, local/forwarded operation, timestamp, host availability and setup faults. Check attribution, fields intentionally omitted, retention/order, actionable diagnostics and aggregate exit status. | P · Add |
| A11 | `ui.get/set` versus `ui.config`: namespacing, delete-on-empty, limits, JSON-compatible data, precedence and re-read on reconnect. A bad config must not erase remembered state. | F/P/M · Add |

### B. Agents, delivery and automations

| ID | Behavior and suggested check | Strategy / status |
|---|---|---|
| B1 | Claude Code/Codex/Pi reports, hooks, screen and transcript readers: fragment records, vary optional fields, mix turns and partial final writes. Extract only the intended outer agent, state and last reply. Include adapter setup/fake fidelity fixtures. | F/P · Add around existing examples |
| B2 | Tracker identity, reserve/spawn/report, process ancestry, reused pane/PID, restored observations, timing of blocked/settled/exited moments. Test stale readings and late reports after replacement separately; two quick turn ends need not imply two events if the contract says at most once. | M/P · Extend observation; replacement is a decision |
| B3 | Send delivery and recovery: FIFO per agent, draft preservation, held/indeterminate sends, late confirmation, eventual release when the relevant turn ends, crash between save/paste/confirm. Check persisted and visible effects, not just status. | M · Extend existing send models |
| B4 | Wait identity, timeout boundaries, persisted first answer, retry and expiry. A later turn, failed save or stale prune cannot substitute a different answer. | M/P · Extend existing wait models |
| B5 | Human answers, screen hashes, literal input, stale dialogs, text envelopes, and input normalization. Compare accepted input with what the fake received; a refused stale input sends nothing. | F/P/M · Extend input model and text fuzz |
| B6 | Attention and marks: returned/seen times, snooze expiry, settle/pin, human versus agent actions, local versus network semantics. Generate histories including a fresh ask between displaying and marking an old one. | P/M · Extend attention fuzz |
| B7 | Launch, fork, resume and restart: preserve conversation and checkout; restart addresses the exact idle local run and succeeds only after the replacement reports the right conversation. Inject launch, veto, late-report and missing-file outcomes. | P/M · Add; supplement existing E2Es |
| B8 | Skill discovery, model and effort catalogs, default kind and launch args. Generate directory trees, scope, duplicates, adapter-specific insertion text, failed scans, cache expiry and overlapping refreshes. An incomplete or older scan must not win. | F/P/M · Add |
| B9 | Automation definitions, templates and schedules. Generate config/API equivalents, daily/weekday/interval/one-shot schedules, DST transitions, missed occurrences, placeholders and target recipes. A missing daily clock skips the day; a repeated clock runs once. | F/P · Extend schedule fuzz |
| B10 | Admission, causes and run bookkeeping: capped, failed, paused, shadowed, already running or previous send pending; manual turn after an automation turn; interrupted run and history retention. Compare policy decisions at hour/restart boundaries. | M/P · Extend admission/cause |
| B11 | Automation program and hook execution: permitted functions per context, typed options, call order, deadlines, veto/supply, ignored notification returns, failure handling and interrupted state reuse. Use generated **benign, bounded scripts** and injected command results. | F/P/M · Add |

### C. Sessions, Git, worktrees, mux adapters and restore

| ID | Behavior and suggested check | Strategy / status |
|---|---|---|
| C1 | Session inventory, internal/hidden rows, stable IDs, category fallback, alerts, create/unique naming and clears. Race create/spawn/worktree claims; a rename cannot retarget a stale action. | P/M · Extend ID fuzz; some naming is by construction |
| C2 | Switch, preview and remove: target the right host/window/pane; cancellation, hooks, removal blocks, caller handoff, cleanup and confirmation must describe the same session. | M/P · Extend session-removal model |
| C3 | tmux/Rex topology parsing, capture, capabilities, split geometry and active panes. Generate rectangles and splits; all represented panes occur once. Run contract examples against real supported backends, not only the fake. | F/P · Extend layout fuzz |
| C4 | Git identity, project/PR association, CI/review status, stacks/slots and metadata cache. Generate branch graphs, missing PRs, ties, changed origins and failed or out-of-order enrichers. One lookup must not overwrite unrelated metadata. | F/P/M · Add |
| C5 | Repo discovery, trust-by-content, profiles and Lua layout/config decoding. Vary roots, changed files, setup env, copied/symlinked files and supported shorthands. A changed file isn’t the previously approved file. | F/P · Add |
| C6 | Worktree creation, collision/reopen, fork PR policy, adopt, setup/retry and first prompt timing. Generate start × profile × existing checkout and failures at each step; never reopen the wrong line or run setup for a supplied checkout. | P/M · Add |
| C7 | Merge/rebase/squash, conflicts, dirty/untracked files, keep/remove and prune. Generate small real Git DAGs; compare refs, files and checkout locations before/after. Conflict or refusal must not be mistaken for a successful merge. | P/M · Add |
| C8 | Worktree teardown, last-session removal and recovery. Interleave new edits, session creation, failed teardown and restart; preserve live checkouts and the recorded line policy. | M · Extend existing removal model |
| C9 | Layout capture, settle, pin/discard and new boot. Out-of-order or empty captures cannot destroy the usable pin; disabling snapshots must leave saved layouts alone. | M/P · Extend layout-pin |
| C10 | Restore plan, dry run, `layout_only`, program allowlist, active selections, absent programs/dirs and partial failure. Compare plan and rebuilt topology for stable inputs. Layout-only must not start an agent; existing sessions stay untouched. | P/M · Add around existing restore E2Es |
| C11 | Working changes API and Git diff production: pane→checkout resolution, staged/unstaged/untracked/binary/deleted/renamed files, size/truncation limits and file identity. Check only claims the response makes; a truncated patch is not a complete diff. | F/P · Add; pair with R7 |

### D. Picker, CLI and MCP

| ID | Behavior and suggested check | Strategy / status |
|---|---|---|
| T1 | Picker mode/key dispatch: insert/normal, merged Esc/Alt, help, confirm, reply/answer, forms and automation modes. Generate keys with a model of the active mode; cancel never performs the pending operation. | F/P/M · Add on picker core, replay in PTY |
| T2 | Filtering, categories, sorting, tags, expanded windows, stable selection, pagination, themes and status/footer precedence. Vary dimensions, names, ties, disappearing rows and persisted settings. Test visible identities and usable bounds, not exact color screenshots. | P/M · Add |
| T3 | Reply/answer target, preview, queued keys, background enrichment and late task completion. Reorder completions across selection/replacement. An old result must not redirect a draft or display another pane as current. | M · Extend picker reply/reconnect |
| T4 | Create/fork/restart/restore forms, model/effort and skill completions. Host or kind changes invalidate only dependent choices; insertion replaces the token at the caret; send targets and restoration mode match what was confirmed. | F/P/M · Add |
| T5 | Inbox and automations: group, pin, sort, hide/show, status icons, selected agent in split panes, run actions and detail refresh. Check host-qualified selection and old-host fallbacks; compare shared results with the browser. | P/M · Add |
| T6 | CLI/help, MCP tools, JSON/text results, flags, errors, command/feature discovery, host links and QR destinations. Generate well-formed invocations and expected API requests using the parity registry; test intentional omissions too. | F/P · Add; keep goldens for stable public output |

### E. Browser, terminal and cross-client behavior

| ID | Behavior and suggested check | Strategy / status |
|---|---|---|
| R1 | Browser event mirror, socket lifecycle, reconnect, version changes and old in-flight responses. Compare after each synchronization checkpoint with an independent host/row map. Include embedded and external web client connections. | P/M · Add on top of mirror fixtures and reconnect E2Es |
| R2 | Filter/order, inbox marks, placement, capability-aware actions, session/window labels and create/fork/restore forms. Use common Go/TS fixtures, new generated cases, and independently expected row and target IDs. | P · Extend cross-language fixtures |
| R3 | UI navigation: fragment round trips, back/forward, direct links, selected IDs, mobile/full-screen versus split, focus restoration, polling, preview and scroll-follow. Reader-scrolled-up is distinct from pinned-to-bottom; resizing must not lose drafts. | F/P/M · Add; selected paths need a real browser |
| R4 | Terminal keys, ANSI/color reduction, font/grid geometry and byte/text boundaries. Generate Unicode, empty/chunked content, cursor modes, dimensions and boundary sizes; test pass-through as well as intentional transformations. | F/P · Add; no dedicated JS coverage fuzzer needed initially |
| R5 | Terminal stream ownership across browser/daemon/backend: multiple streams, last fit/release, delayed acknowledgments, redraw after lag, disconnect/end and local-only support. Test muxsy’s decisions, not xterm.js’s emulation. | M/P · Fit ownership pilot above; redraw, command failures and cross-connection ordering remain open |
| R6 | Reply, answer, skill completion and annotation drafts: change agents, deadlines, out-of-order lookups, reconnect/pair again and switch Text/Terminal. Drafts stay scoped; literal human answers are never composed as annotated messages. | P/M · Add around hook and browser tests |
| R7 | Changes page and annotations: patch parsing, side/line numbering, selected ranges, reverse drags, hunk boundaries, text excerpts, file switches and serialization of multiple drafts. Compare with generated original/edited text, not a second copy of the parser. | F/P · Add; preserve existing `changeModel`/`diffAnchor` examples |
| R8 | Automation lists and actions, confirmation, double submits, view settings and slow refreshes. A completed command can update its own record but not the newly selected one. | M/P · Add |
| R9 | Public browser client library, named external client, configured settings, embedded/preview versus daemon-backed data. Check documented compatibility, remount/reconnect, and that preview fixtures remain representative—not that preview proves live behavior. | P/M · Add |
| R10 | Whole tasks across API, CLI, MCP, picker and browser. Use `docs/client-parity.md`: browser fork-PR instructions, remote-host create, nondefault tuning and picker fork submission have focused E2E replays above. Compare final target/effect, not keys or HTML. | P + selected E2E replays · Add |

## Mutation candidates

Run a narrow, green suite against a disposable change. Count detection only when the intended assertion fails, not when the project stops building. A surviving change may identify a missing case, a weak assertion or a difference outside the contract.

| Priority / inventory IDs | Deliberate fault in an isolated copy | Observation that should fail |
|---|---|---|
| **Pilot 1 — Go event mirror (A5)** | Accept an event at the already-applied sequence. | Replay a removal at the current cursor: the session must remain and the caller must see “unchanged.” |
| **Pilot 2 — TS diff annotations (C11/R7)** | Read old-side text for a new-side selection, or omit the last selected line. | Assert the exact excerpt, side and inclusive interval against the original line arrays; a nonempty excerpt alone won’t catch it. |
| Next — browser mirror and async views (R1/R3/R6, T3) | Match a row on short ID alone; accept a stale fetch after the user changes agents. | Same-ID rows on another host survive; B’s pane and outgoing reply never contain A’s draft or preview. |
| Next — forms, keys and display rules (T1/T2/T4/T5, R2/R4/R8) | Drop the caret suffix on completion, invert an arrow mode, put missing PRs first, or dispatch a cancelled action. | Check resulting text and caret, exact key bytes, visible row IDs, or **no** command. Mutating CSS values just to change screenshots is not useful. |
| Terminal ownership (R5) | Restore the original size when the first of two readers leaves, or honor an old fit after the last release. | The backend’s observed size and ownership are correct at each checkpoint. First kill the variant in a controlled Go test; use a single browser replay for wiring. |
| Identity, policy and persistence (A1–A4/A6–A11, C1/C2) | Confuse two host-local identities, lose a refusal reason, report success after a failed save, or apply a rejected config. | Assert both the public result and the state left behind: correct owner, no unintended writes, last good value after reopen, or no new action. Use local test fixtures. |
| Agents, waits and delivery (B1–B8) | Let an old turn answer the next wait; let a late scan overwrite a refresh; expire a snooze one tick early. | The original wait answer, catalog or attention mark remains correct for its own run and time. Test the actual Go guard in addition to any broken TLA+ variant. |
| Automations and Lua (B9–B11) | Count a skipped run toward the cap; admit a second pending send; continue past a veto. | Assert run outcome, recorded cause and exact number of downstream calls, including zero. |
| Worktrees, enrichment and restore (C3–C10) | Drop one pane, ignore keep-line, reuse stale PR metadata after a branch change, or resume a program in layout-only mode. | Check pane multiset, scratch Git refs/files, selected PR, or launch count—not just a success status. |
| Public consumers and parity (T6/R9/R10) | Drop a supported request parameter or return the other client’s remembered setting. | An external-client/CLI/MCP contract test must observe the wrong argument or response. Prefer a narrow contract test over rerunning every E2E per mutant. |

Use existing smoke, parity, lint and install checks for generated files, imports and packaging. Leave styling to visual and accessibility checks. Models and mocks cannot establish SQLite's own durability or what an external agent received without a receipt.
