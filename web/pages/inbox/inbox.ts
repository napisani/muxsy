// The inbox: every agent grouped by what it needs from a person, as
// internal/ui/present/inbox.go groups it, so every client orders it alike.
import type { Agent, Session, SessionList } from "../../api/contracts.ts";
import { Attention } from "../../model/lamp.ts";
import type { MarkParams } from "../../model/marks.ts";
import { ago, asking, AgentState, categoryIndex, compareText, displayName, hostOf, place, qualified, stateWord } from "../../model/present.ts";
import { searchMatches } from "../../model/search.ts";

const sections = [
  Attention.needsYou,
  Attention.unread,
  Attention.working,
  Attention.idle,
  Attention.snoozed,
  Attention.settled,
] as const;

const titles = {
  [Attention.needsYou]: "Needs you",
  [Attention.unread]: "Unread",
  [Attention.working]: "Working",
  [Attention.idle]: "Idle",
  [Attention.snoozed]: "Snoozed",
  [Attention.settled]: "Settled",
} satisfies Record<(typeof sections)[number], string>;

// sectionTitle names a group; one a newer daemon adds keeps its own name.
export function sectionTitle(section: string): string {
  return Object.entries(titles).find(([status]) => status === section)?.[1] ?? section;
}

export type InboxRow = {
  agent: Agent;
  // session is the visible session showing the agent's pane, if any.
  session?: Session;
  section: string;
  // address names the agent to the daemon, qualified with its host.
  address: string;
};

export function inboxRowName(row: InboxRow): string {
  return row.session ? displayName(row.session.name) : "no session shows it";
}

export function filterInbox(rows: readonly InboxRow[], query: string): readonly InboxRow[] {
  if (!query) {
    return rows;
  }
  return rows.filter((row) => searchMatches(query, row.session?.name ?? "", row.agent.kind, row.address));
}

export function bulkMarks(rows: readonly InboxRow[], action: "seen" | "settle"): MarkParams[] {
  const marks: MarkParams[] = [];
  for (const { agent, address } of rows) {
    const attention = agent.attention;
    if (!attention?.returned_at) {
      continue;
    }
    const failed = attention.status === Attention.needsYou && attention.reason === "failed";
    if (attention.status === Attention.unread || failed || (action === "settle" && attention.status === Attention.idle)) {
      marks.push({ agent: address, action, through: attention.returned_at });
    }
  }
  return marks;
}

export function sectionOf(agent: Agent): string {
  if (agent.attention) {
    return agent.attention.status;
  }
  if (asking(agent)) {
    return Attention.needsYou;
  }
  return agent.state === AgentState.working ? Attention.working : Attention.idle;
}

function rank(section: string): number {
  const index = sections.findIndex((known) => known === section);
  return index < 0 ? sections.length : index;
}

function returned(agent: Agent): number {
  return Date.parse(agent.attention?.returned_at ?? agent.since) || 0;
}

export function inboxCategoryIndex(row: InboxRow, categories: readonly string[]): number {
  return row.session ? categoryIndex(categories, row.session.category) : Math.max(categories.length, 1);
}

export function inboxCategoryName(categories: readonly string[], index: number): string {
  if (index >= Math.max(categories.length, 1)) {
    return "No session";
  }
  return categories[index] || "Default";
}

export function inbox(list: SessionList, groupByCategory = false): InboxRow[] {
  const sessionOf = place(list.all.filter((session) => !session.hidden));
  const rows = list.agents.map((agent) => ({
    agent,
    session: sessionOf(agent),
    section: sectionOf(agent),
    address: qualified(hostOf(agent.host), agent.id),
  }));
  return rows.toSorted((a, b) => {
    if (a.section !== b.section) {
      return rank(a.section) - rank(b.section) || (groupByCategory ? compareText(a.section, b.section) : 0);
    }
    if (groupByCategory) {
      const category = inboxCategoryIndex(a, list.categories) - inboxCategoryIndex(b, list.categories);
      if (category !== 0) {
        return category;
      }
    }
    const pinned = Number(Boolean(b.agent.attention?.pinned)) - Number(Boolean(a.agent.attention?.pinned));
    if (pinned !== 0) {
      return pinned;
    }
    const recent = returned(b.agent) - returned(a.agent);
    return recent || compareText(a.address, b.address);
  });
}

// folded are the sections the inbox keeps out of sight until asked.
export function folded(section: string): boolean {
  return section === Attention.snoozed || section === Attention.settled;
}

// Said is a row's second line, as the picker's inbox writes it, and how long
// ago the agent got there, which the row sets apart.
export type Said = { text: string; age: string };

export function what(row: InboxRow, now: number): Said {
  const attention = row.agent.attention;
  if (!attention) {
    return { text: stateWord(row.agent), age: ago(row.agent.since, now) };
  }
  const age = ago(attention.returned_at, now);
  switch (attention.status) {
    case Attention.needsYou:
      return { text: attention.reason === "failed" ? "its turn failed" : stateWord(row.agent), age };
    case Attention.unread:
      return { text: attention.reason === "exited" ? "exited" : "finished", age };
    case Attention.working:
      return { text: "working", age };
    case Attention.snoozed: {
      const until = attention.snoozed_until ? new Date(attention.snoozed_until) : undefined;
      return { text: until ? `snoozed until ${until.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}` : "snoozed", age: "" };
    }
    case Attention.settled:
      return { text: "settled", age: "" };
  }
  return { text: "idle", age };
}
