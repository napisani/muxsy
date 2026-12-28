# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

One developer, the person running muxsy on their own hosts, with several coding
agents (Claude Code, Codex, Devin, Pi) working at once in tmux or Rex sessions across
machines. They use the web UI in three situations:

- away from the desk, on a phone, while agents keep working;
- glancing from a second device at the desk, beside the main screen;
- at a desktop browser as a full alternative to the tmux picker, keyboard included.

## Product Purpose

muxsy is a daemon on each host that is the source of truth for that host's
terminal sessions and the coding agents running in them. The web UI is another
client of the same daemon API as the terminal picker, and does everything the
picker does: list and filter sessions across hosts, preview a pane or an agent's
last reply, reply to or answer an agent, create, fork and remove sessions, move
an attached terminal to a session, the inbox and automations.

Its main job is unblocking agents: see which agent waits on you, read its screen
or last reply, and answer it, without being at the terminal. Success is an agent
waiting on a question for minutes, not hours, because its person answered from
wherever they were.

## Positioning

The agents' state comes from the agents' own hooks, not from scraping, and the
daemon knows every host's sessions, so one page shows every machine's agents
and what each needs. Answering an agent types into its real terminal: the page
shows the actual screen the agent shows, and keys go only to the screen that was
seen.

## Operating Context

- The daemon serves the page on its network listener, which admits only
  loopback, private-LAN and tailnet peers. A browser pairs once with a code
  from `muxsy host pair`, as another host does.
- A phone has no terminal of its own: "switch" moves one of the person's
  attached tmux or Rex clients, chosen when several are attached.
- Agents run long turns; most visits are short: what changed, what needs me,
  answer, leave.
- Terminology to keep: Session, Window, Pane, Agent, Host, Category, Inbox,
  Send, Worktree, Automation, as `CONTEXT.md` defines them.

## Capabilities and Constraints

- Parity with the picker is required; [Picker controls](docs/user-guide.md#picker-controls)
  lists its features.
- The daemon holds every decision (agent state, attention, sends, worktrees).
  The page renders facts and calls methods; it redefines no behavior.
- Only a person marks agents seen, snoozed, settled or pinned.
- Stack: React 19 and TypeScript built with Bun, tested with `bun test` and
  linted with oxlint. Like Lab Rat, the app organizes pages, components and
  hooks with colocated CSS modules. Nix builds the page for the Go binary.
- Undecided: a browser terminal that attaches to a pane; not in scope now.

## Brand Commitments

- The name is muxsy, lowercase. `logo.jpg` is its logo.
- Visual lineage: Gen Surface's dark Kanagawa Dragon look is a reference, not a
  dependency. No code is shared between the two projects.
- Voice: plain, short, specific; sentence case; errors say what happened and
  what to do.

## Evidence on Hand

- Real data comes from the daemon at run time: sessions, agents, pull
  requests, automations. Mockups use realistic session and agent names, never
  invented metrics or claims.
- `logo.jpg` in this directory.

## Product Principles

1. What needs the person comes first; everything else waits a tap away.
2. Show the agent's real screen and real words, not a summary of them.
3. Same facts, same names, same actions as the picker, at any size.
4. Short visits: every common action finishes in a few taps from launch.
5. Quiet by default; color carries state, never decoration.

## Accessibility & Inclusion

A solid baseline: WCAG AA contrast, full keyboard use, screen-reader labels,
44px touch targets, and reduced motion respected.
