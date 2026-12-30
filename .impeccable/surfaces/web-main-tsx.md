---
version: 1
slug: "web-main-tsx"
primary_target: "web/main.tsx"
related_targets: ["web/pages/inbox/InboxPage.tsx","web/pages/sessions/SessionsPage.tsx"]
---

# muxsy web: inbox and sessions

Scope: the whole web client (inbox, sessions, session detail, answer, reply, create, fork, automations, help), mobile first. Mode: Operate.
Audience and job: the person running muxsy, on a phone away from the desk, a second device beside it, or a desktop browser. Main job: unblock agents. First screen: what needs me. Parity with the tmux picker's features; the layout may differ.
Constraints: Gen Surface's Kanagawa Dragon palette as lineage, no shared code; names, not codes; density over padding; answering supports the live terminal and the last reply.

## Direction contract

THESIS: The picker's own list, in its order and with its names, read at a glance through one column of lamps down its left edge. It refuses the dashboard of cards and pills.

OWN-WORLD: Two surfaces. What an agent wrote sits on the sumi ground #12120f; the top bar, the lists and the session header sit on the panel #1c1b18 a step above, and the open tab takes the ground so it joins what it shows. Hairline rules #2c2b26, ink #c8c9c2, reply text #dedcd2, muted #a3a197. The open row is tinted amber #2e281d, hover is #262520, and menus and dialogs cast a soft shadow. Lamps carry the andon palette: amber #e6c384 lit means needs you, red #e46876 failed, a teal #7aa89f ring means working, dark means idle or done. Amber is also the one primary-action color. Inter for controls and prose, JetBrains Mono for code, paths and terminal output. Body and source text 14px, small controls 13px. Hierarchy by weight and size, no boxes, no pills.

STORY: The visitor sees which agents wait on them, opens the selected agent, reads its reply or terminal, answers, then opens the next waiting agent or returns to the Inbox.

FIRST VIEWPORT: Phone: header with wordmark and hosts (a down host struck through), one summary line (agents, needs you, working, unread); grouped rows (Needs you, Unread, Working, Idle) in the picker's order on one column grid of lamp, name with agent and host, age; every row collapsed to two lines, about 50px, eleven agents per screen; bottom tabs Inbox, Sessions, Automations with the waiting count. A tapped Inbox row opens the agent full screen, with one compact Text/Terminal switch at the top. On a roomy tablet and desktop the list stays left with its switch, and the selected agent fills the right.
DENSITY AND LONG OUTPUT: Rows are two lines, the second the agent's last line, ellipsized. Every view of agent output opens at its end, follows until the reader scrolls up, and offers Jump to latest only when away from the end; terminal text 11.5px mono, replies 13.5px.
PR MARKS: In lists, under the name, the PR number in its state color, one CI icon (check, cross, hollow dashed ring pending), and a review word only when it needs action (changes, review). The name's line holds only the name and its age. The stack position is in session detail, where everything is spelled out.

FORM: Switchboard lamps, fifth of my ordered list after a steered re-roll; seed:acb9a819fae472b7. Signature interaction: a lamp lights and its row rises into Needs you. A tap opens the detail; Back returns to the same row and scroll position.

FINISH: unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance

FRAME: Inbox and Sessions share one frame at tablet width and up: list, drag handle, session. The list hides from the session header, and its width and state hold everywhere. One header serves every view of a session: identity, a toggle for the chat (Text or Terminal, filled while it shows), tabs whose open one joins the content and closes it (Changes, Files, Widgets, More for plugins), then Next waiting in Inbox and one ⋯ menu of everything done to the session and its agent. Inbox differs only by its attention sections. The list's icon toggle at the left is primary while on. The chat is not a tab: it shows beside any view where both fit. The list is global; every other view choice belongs to its session and returns with it. New per-session features join a tab, More or a menu, never the row itself.

## Unresolved
- Light theme: not required now.
- Browser terminal attach: out of scope.
