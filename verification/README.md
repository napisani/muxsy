# Muxsy verification

TLA+ models for promises that depend on the order of events (crashes, late
reports, two callers, a person acting at the same time), Go guard tests that
tie each model to the code, and Go fuzz targets for pure functions.

## Run it

From the repository root, `sh pub/muxsy/verification/verify.sh [--e2e] [AREA...]`
runs the cases in [`cases`](cases): each model under a checksum-pinned TLC,
then its guard tests, then the fuzz targets. A broken variant must violate
its named invariant, and so must a known finding until the code fixes it.
The `muxsy-verify` project skill says which area covers which code, and how
to triage and update a check. Each model folder's README keeps its history.

## Mutation tests

Run `make test-mutations` from `pub/muxsy`. It discovers Python
`unittest` cases under `verification/mutations/` and reports each fault
separately. These checks are opt-in; they do not run during a normal build.

To cover another fault, add a `test_*` method or a `test_*.py` module in
that directory. Run the focused regression test on unchanged code, change
one decision in a scratch copy, and check for the specific assertion that
should fail. Rerun the unchanged code afterward. A build error or timeout
does not show that the test detected the fault.

## Findings

Fixed, each with a regression test:

- A Send pasted into a person's draft that appeared during its save, or,
  on tmux, after the last screen check.
- An indeterminate Send's late start report confirming the next Send; a Send
  a stopped daemon left submitting not holding later ones.
- A Wait answered by a later turn's question, or by an agent coming up
  ready; an expired Wait giving an unsaved answer; a stale deadline pruning
  a fresh answer.
- A restart deleting a line despite `--keep-line`, or a checkout a live
  session used; a removal deleting a checkout a session opened during its
  teardown, or an edit made between Git's change check and the move.
- The picker showing an old list after a fast reconnect; a reply going to
  a replacement agent or filling another agent's editor.
- A late capture replacing the pinned layout; an old screen or PID check
  overriding a newer report; an automation acting on a stale Send check,
  or missing a turn typed by hand after its own; a block set during the
  removal hooks, or after their final check, ignored.
- `agent.input`'s keys landing on a dialog drawn after its screen check, on
  tmux.

Open, each a `finding` case:

- **send-delivery, agents:** on Rex, the final screen check and the paste,
  or an input's keys, are two calls: Rex offers no write that checks the
  screen first (`mux.Guarded`). Rex was not installed here to verify one.
- **send-delivery, agents, everywhere:** a key the agent has read and not
  yet drawn, or a dialog it has changed and not yet drawn, is invisible to
  any screen check. Closing it needs the agent to say what it received.

## Not verified, and why

- **Analyzed, holds by construction:** session names (one claim slot shared
  by session creation, spawn and worktree creation); two restores (a mutex);
  a restore meeting a person's new session of the same name (tmux refuses
  the duplicate); a reboot between reading the boot id and the topology (the
  settle time keeps that capture from being saved).
- **Not modeled yet:** a late report from an agent the pane has since
  replaced (managed launch IDs have a daemon guard); agent events merging
  two quick turn ends into one `agent.settled` (allowed by "at most once");
  the relay's resume across a peer restart; a viewer switching between
  parking and the kill; init.lua's reload
  keeping the last good config.
- **Out of reach of these tools:** confirming which Send started a turn
  without a receiver-side Send id; SQLite durability; tmux's own escaping
  (tested against a real tmux in `internal/mux/tmux`).
