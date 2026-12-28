// Builders for tests: a session and an agent with what the daemon always
// sends, and only what a test names besides.
import type { Agent, Facet, Session, SessionList } from "../api/contracts.ts";
import { asking } from "./present.ts";

function definitions(categories: readonly string[]): Facet[] {
  return [
    {
      key: "category",
      title: "Category",
      values: categories,
      default: categories[0],
      other: "Uncategorized",
      none: "No session",
    },
    { key: "host", title: "Host" },
    { key: "repo", title: "Repo", none: "No repo" },
    {
      key: "state",
      title: "State",
      values: ["needs_you", "unread", "working", "idle", "snoozed", "settled"],
      names: {
        needs_you: "Needs you",
        unread: "Unread",
        working: "Working",
        idle: "Idle",
        snoozed: "Snoozed",
        settled: "Settled",
      },
      none: "No agent",
    },
    { key: "kind", title: "Agent", none: "No agent" },
  ];
}

export function session(name: string, more: Partial<Session> = {}): Session {
  const project = more.metadata?.project;

  return {
    host: "local",
    short_id: `s-${name}`,
    id: `$${name}`,
    name,
    last_attached: "",
    metadata: { pull_request: { found: false } },
    freshness: 0,
    scanned_at: "0001-01-01T00:00:00Z",
    windows: [
      {
        id: `@${name}`,
        index: 0,
        name: "main",
        active: true,
        panes: [{ id: `%${name}` }],
      },
    ],
    facets: {
      host: [more.host ?? "local"],
      category: [more.category ?? ""],
      repo: project ? [project] : [],
    },
    ...more,
  };
}

export function agent(id: string, more: Partial<Agent> = {}): Agent {
  const shown = {
    id,
    kind: "claude",
    session: "",
    pane: `%${id}`,
    state: "working",
    source: "hook",
    since: "2026-12-01T10:00:00Z",
    ...more,
  };

  return {
    facets: {
      host: [shown.host ?? "local"],
      kind: [shown.kind],
      state: [
        shown.attention?.status ?? (asking(shown) ? "needs_you" : "working"),
      ],
    },
    ...shown,
  };
}

export function list(more: Partial<SessionList> = {}): SessionList {
  return {
    all: [],
    categories: [],
    facets: definitions(more.categories ?? []),
    host_states: [],
    warnings: [],
    agents: [],
    ...more,
  };
}
