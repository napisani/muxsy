---
name: muxsy-verify
description: "Formal checks of muxsy's promises: TLA+ models under a pinned TLC, the Go guard tests that tie each model to the code, and generated-input tests of pure functions. Use when a change touches code an area below covers, or when a verification model or guard test fails."
---

# Verify muxsy

Tests cover the orders someone wrote; the TLA+ models here explore every
order of their steps: daemon crashes, a person typing, late reports, two
callers at once. Each model step names the code it stands for, and Go
**guard tests** pin those steps in the real code. A model passing says the
design holds; its guard tests passing say the code still has that design.
Pure functions are checked with Go fuzz targets on generated inputs.

## Choose the workflow

Use this runbook for changes to a covered area. For a new high-consequence
invariant, use `/create-formal-verification-skill` to extend this index, its
area references and `verification/cases` rather than starting another runner.
When changes landed without checking the model, use
`/maintain-formal-verification-skill` to audit drift since the area's sync
commit. For cross-client checks, record the Go and web observations separately
and the guard or replay that exercises each one. A change on either side can
invalidate the mapping without changing the spec.

For choosing between formal verification and a test on real code, see
[Choosing a test](../../../docs/architecture/testing.md#choosing-a-test).

## Areas

Each area's reference holds its properties, guards, scope, covered code
and **sync commit**: the commit at which the verification was last
confirmed to describe that code. `pub/muxsy/verification/README.md` lists
the open findings and what is not verified yet, with why.

| Area | Covers | Reference |
| --- | --- | --- |
| `send-delivery` | typing a Send, confirming it, holding later ones, a Send's Wait and its stored answer | [send-delivery.md](references/send-delivery.md) |
| `worktrees` | removing a worktree, by request or with its last session, and resuming it after a restart | [worktrees.md](references/worktrees.md) |
| `automations` | an occurrence's admission, and the cause that keeps an automation from triggering itself | [automations.md](references/automations.md) |
| `agents` | folding reports and screen checks into an agent's state; `agent.input` | [agents.md](references/agents.md) |
| `sessions` | removing a session: blocks, vetoes, the kill | [sessions.md](references/sessions.md) |
| `layouts` | saving the layout and pinning the last run's across a multiplexer restart | [layouts.md](references/layouts.md) |
| `pairing` | tickets, network connections and revoking a pairing | [pairing.md](references/pairing.md) |
| `clients` | the event feed a client mirrors and resumes; the picker's reply bar | [clients.md](references/clients.md) |
| `terminal-fit` | releasing a fitted window while tmux still owes a reply; two streams sharing a window | [terminal-fit/README.md](../../../verification/terminal-fit/README.md) |
| `functions` | pure functions on generated inputs: layouts, list diffs, printable text, envelopes, attention, schedules, short ids, Git patch ownership | [functions.md](references/functions.md) |

## Steps

1. **Find the areas the change touches.** For each area, run
   `git diff --stat <sync commit> -- <covered files>` with the reference's
   Coverage table, and read the hunks in the listed functions. Also look
   for new code that writes state an area guards, wherever it lives: that
   is covered code too.
   Done when you can name each touched area and covered function, or say
   that none is touched.

2. **Run the check** from the repository root:

   ```sh
   sh pub/muxsy/verification/verify.sh AREA...          # models, guards, fuzz
   sh pub/muxsy/verification/verify.sh --e2e AREA...    # plus real-daemon replays
   ```

   No AREA runs them all. Use `--e2e` when the reference's guard table
   names an e2e test for the guard you touched. The script pins TLA+ Tools
   v1.7.4 by checksum (needs Java 11+, downloads once to
   `~/.cache/muxsy-verification`; `TLC_JAR` names another copy). A broken
   variant prints `counterexample ... as expected`: the check showing it can
   still fail. A **finding** prints `known finding ... still breaks`: a bug
   the reference describes, kept until the code fixes it; then its case
   flips to `pass`. Neither is a failure. Cases live in
   `pub/muxsy/verification/cases`.
   If `go test` stops with `flag provided but not defined: -std`, the
   shell's `GOROOT` names another Go; rerun with `env -u GOROOT`.
   Done when the script exits 0, or you hold its `UNEXPECTED` and `FAIL`
   lines and the output directory it printed.

3. **Read every model result with `/statechart`.** Give it the spec and
   config. It shows each violation as its shortest path in plain words, and
   charts the state graph for a pass. Ask the user to run it if you cannot
   invoke it.

4. **Triage each failure**, then **update the verification** if the change
   was intended (both below).

## Triage

- **A guard test fails.** The code no longer has a guard a model assumes.
  Find it in the area's guard table and read its variant config: that
  counterexample is the harm. Treat it as a bug in the change unless the
  change replaces the guard with another; then update the model and show
  the new guard holding the property.
- **A passing config now fails, or a variant now passes.** Someone edited a
  model or property: read `git log -p pub/muxsy/verification` and check the
  edit against Updating.
- **A fuzz target fails.** Go saves the input under the package's
  `testdata/fuzz`; rerun it with `go test -run` to read the failure, and
  keep the input as a regression once the bug is fixed.
- **Real bug or modeling error?** Replay the counterexample against the
  code, one model action per step, at the seams the area names. If a step
  cannot happen in the code, the model is wrong: fix it and say which step.
  If every step happens, it is a bug: report it as the path in the code's
  words. Never weaken a property or a model until it passes.

## Updating

When a change to covered code is intended:

- Change the model action from the code before rerunning, never to make a
  check pass. One indivisible step in the code (one SQLite transaction, one
  tmux command, one critical section under a lock) is one action; two calls
  with a gap between them are two actions.
- Change a property only when the promise changes on purpose, with the
  evidence: an ADR, `docs/domain`, or the tests.
- A new guard gets a guard test and a variant config that removes it; add
  both to `cases` and the area's guard table, and see the variant break.
- Move an area's sync commit only after its models and tables describe the
  code at the new commit and `verify.sh --e2e AREA` gives the expected
  results.
