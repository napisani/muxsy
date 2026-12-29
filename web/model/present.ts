// How every muxsy client shows the daemon's facts, as internal/ui/present
// does for the picker: an agent's state in words, a name across hosts, the
// session that shows an agent's pane, and the order of recent sessions.
import type { Agent, Pane, Session, Window } from "../api/contracts.ts";
import { LOCAL_HOST } from "../api/rpc-methods.ts";

// Local agents have an empty host, while sessions use local.
export function hostOf(host: string | undefined): string {
  return host ? host : LOCAL_HOST;
}

export function qualified(host: string | undefined, name: string): string {
  return !host || host === LOCAL_HOST ? name : `${host}/${name}`;
}

function paneKey(host: string | undefined, pane: string): string {
  return `${hostOf(host)}\u0000${pane}`;
}

// privateUse are the characters only a patched font, such as a Nerd Font,
// draws; a name that starts with one, such as a branch icon, shows a box
// anywhere else.
const privateUse =
  /[\u{E000}-\u{F8FF}\u{F0000}-\u{FFFFD}\u{100000}-\u{10FFFD}]/gu;

// displayName is a name as the page draws it: without the private-use
// characters a browser has no font for.
export function displayName(name: string): string {
  return name.replace(privateUse, "").replace(/\s+/g, " ").trim() || name;
}

// paneProgram is what a pane runs, as a person names it: the kind of the agent
// in it, whose process the multiplexer may name by its runtime (Pi runs on
// Node), else the program the multiplexer reports (present.PaneProgram).
export function paneProgram(
  host: string,
  pane: Pane,
  agents: readonly Agent[],
): string | undefined {
  const window: Window = {
    id: "",
    index: 0,
    name: "",
    active: false,
    panes: [pane],
  };

  return agentsIn(host, [window], agents)[0]?.kind ?? pane.program;
}

// windowName is a window's name as a person reads it: one tmux still names
// after its active pane's program takes that program's name as paneProgram
// gives it (present.WindowName).
export function windowName(
  host: string,
  window: Window,
  agents: readonly Agent[],
): string {
  const active = window.panes.find(
    (pane) => pane.active && pane.program && pane.program === window.name,
  );

  return active
    ? (paneProgram(host, active, agents) ?? window.name)
    : window.name;
}

// sessionKey names a session across hosts, as the page's address holds it.
export function sessionKey(session: Session): string {
  return `${session.host}/${session.short_id ?? session.id}`;
}

// Placement finds the session that shows each agent's pane.
export type Placement = (agent: Agent) => Session | undefined;

export function place(sessions: readonly Session[]): Placement {
  const placed = new Map<string, Session>();

  for (const session of sessions) {
    for (const window of session.windows) {
      for (const pane of window.panes) {
        placed.set(paneKey(session.host, pane.id), session);
      }
    }
  }

  return (agent) => placed.get(paneKey(agent.host, agent.pane));
}

// agentsIn are the agents in the panes of windows on host, in pane order.
export function agentsIn(
  host: string,
  windows: readonly Window[],
  agents: readonly Agent[],
): Agent[] {
  const found: Agent[] = [];

  for (const window of windows) {
    for (const pane of window.panes) {
      for (const agent of agents) {
        if (agent.pane === pane.id && hostOf(agent.host) === hostOf(host)) {
          found.push(agent);
        }
      }
    }
  }

  return found;
}

export const AgentState = {
  working: "working",
  awaitingApproval: "awaiting_approval",
  awaitingInput: "awaiting_input",
  blocked: "blocked",
  settled: "settled",
  unknown: "unknown",
  exited: "exited",
} as const;

// askingState reports whether an agent in state waits on a person, which
// agent.input answers.
export function askingState(state: string): boolean {
  return (
    state === AgentState.awaitingApproval ||
    state === AgentState.awaitingInput ||
    state === AgentState.blocked
  );
}

export function asking(agent: Agent): boolean {
  return askingState(agent.state);
}

export function projectBranch(session: Session): string {
  return [session.metadata.project, session.metadata.line]
    .filter(Boolean)
    .join(" · ");
}

// stateText is an agent's state in words, as the picker writes it.
export function stateText(agent: Agent): string {
  if (agent.restored) {
    return "not reported since the daemon restarted";
  }

  switch (agent.state) {
    case AgentState.working:
      return "working";
    case AgentState.awaitingApproval:
      return "waiting for approval";
    case AgentState.awaitingInput:
      return "asking a question";
    case AgentState.blocked:
      return "waiting on something on its screen";
    case AgentState.unknown:
      return "state not known yet";
    case AgentState.exited:
      return "exited";
    case AgentState.settled:
      if (agent.outcome === "aborted") {
        return "stopped";
      }

      return agent.outcome === "errored" ? "failed" : "finished";
  }

  return agent.state;
}

// stateIcon is how the picker shows an agent's state (present.Icon); empty for
// an agent that exited.
export function stateIcon(agent: Agent): string {
  if (agent.restored) {
    return "❔";
  }

  switch (agent.state) {
    case AgentState.working:
      return "🤖";
    case AgentState.awaitingApproval:
      return "✋";
    case AgentState.awaitingInput:
      return "💬";
    case AgentState.blocked:
      return "⏸";
    case AgentState.unknown:
      return "❔";
    case AgentState.settled:
      return settledIcon(agent.outcome);
  }

  return "";
}

function settledIcon(outcome: string | undefined): string {
  switch (outcome) {
    case "ok":
      return "✅";
    case "aborted":
      return "⏹";
    case "errored":
      return "❌";
  }

  return "";
}

// statusIcons are the icons of the agents in windows, each distinct icon once
// in pane order, as the picker's session row shows them (present.Status).
export function statusIcons(
  host: string,
  windows: readonly Window[],
  agents: readonly Agent[],
): string[] {
  const icons: string[] = [];

  for (const agent of agentsIn(host, windows, agents)) {
    const icon = stateIcon(agent);

    if (icon !== "" && !icons.includes(icon)) {
      icons.push(icon);
    }
  }

  return icons;
}

// stateWord is an agent's state where a list row has a few words to spare: an
// agent not heard from since the daemon restarted is "unconfirmed", which the
// open agent spells out with stateText.
export function stateWord(agent: Agent): string {
  return agent.restored ? "unconfirmed" : stateText(agent);
}

import { compareText } from "./compare-text.ts";

export { compareText };

// byRecency orders sessions most recently attached first, never-attached last.
export function byRecency(sessions: readonly Session[]): Session[] {
  const attached = (session: Session) => {
    const value = Number.parseInt(session.last_attached, 10);

    return Number.isNaN(value) ? undefined : value;
  };

  return sessions.toSorted((a, b) => {
    const left = attached(a);
    const right = attached(b);

    if ((left === undefined) !== (right === undefined)) {
      return left === undefined ? 1 : -1;
    }

    return (right ?? 0) - (left ?? 0);
  });
}

// originText is who started an agent and its labels, as the picker shows
// them: "by g4 · job=x, role=worker", or "" for an agent a person started
// with no labels.
export function originText(agent: Pick<Agent, "initiator" | "labels">): string {
  const parts: string[] = [];

  const who =
    agent.initiator?.kind === "person"
      ? undefined
      : agent.initiator?.id || agent.initiator?.kind;

  if (who) {
    parts.push(`by ${who}`);
  }

  const keys = Object.keys(agent.labels ?? {}).sort();

  if (keys.length > 0) {
    parts.push(
      keys.map((key) => `${key}=${agent.labels?.[key] ?? ""}`).join(", "),
    );
  }

  return parts.join(" · ");
}

export function elapsed(start: string, end: number): string {
  const seconds = Math.floor(Math.max(0, end - Date.parse(start)) / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);

  return [
    hours ? `${hours}h` : "",
    minutes ? `${minutes % 60}m` : "",
    `${seconds % 60}s`,
  ].join("");
}

export function contextLeft(agent: Agent) {
  const sample = agent.resources?.context;

  if (!sample || sample.window <= 0 || sample.used < 0) {
    return undefined;
  }

  const remaining = Math.max(0, sample.window - sample.used);

  return {
    ...sample,
    remaining,
    percent: Math.round((remaining / sample.window) * 100),
  };
}

// ago is how long ago a moment was, short: "now", "4m", "3h", "2d".
export function ago(since: string, now: number): string {
  const at = Date.parse(since);

  if (Number.isNaN(at) || at <= 0) {
    return "";
  }

  const minutes = Math.floor(Math.max(now - at, 0) / 60_000);

  if (minutes < 1) {
    return "now";
  }

  if (minutes < 60) {
    return `${minutes}m`;
  }

  const hours = Math.floor(minutes / 60);

  return hours < 48 ? `${hours}h` : `${Math.floor(hours / 24)}d`;
}

/** Orders two reviews' IDs: by number when their host numbers them, else as text. */
export function compareReviews(a: string, b: string): number {
  const difference = Number(a) - Number(b);

  return Number.isNaN(difference) ? compareText(a, b) : difference;
}
