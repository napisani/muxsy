// Builders for tests: a session and an agent with what the daemon always
// sends, and only what a test names besides.
import type { Agent, Session, SessionList } from "../api/contracts.ts";

export function session(name: string, more: Partial<Session> = {}): Session {
  return {
    host: "local",
    short_id: `s-${name}`,
    id: `$${name}`,
    name,
    last_attached: "",
    metadata: { pull_request: { found: false } },
    freshness: 0,
    scanned_at: "0001-01-01T00:00:00Z",
    windows: [{ id: `@${name}`, index: 0, name: "main", active: true, panes: [{ id: `%${name}` }] }],
    ...more,
  };
}

export function agent(id: string, more: Partial<Agent> = {}): Agent {
  return {
    id,
    kind: "claude",
    session: "",
    pane: `%${id}`,
    state: "working",
    source: "hook",
    since: "2026-12-01T10:00:00Z",
    ...more,
  };
}

export function list(more: Partial<SessionList> = {}): SessionList {
  return { all: [], categories: [], host_states: [], warnings: [], agents: [], ...more };
}
