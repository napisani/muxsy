// The inbox: every agent grouped by what it needs from a person, as
// internal/ui/present/inbox.go groups it, so every client orders it alike.
import type { Agent, Session, SessionList } from "../../api/contracts.ts";
import { Attention } from "../../model/lamp.ts";
import { facets, mergeFacets, type FacetValues } from "../../model/facet.ts";
import { seenOnOpen, type MarkParams } from "../../model/marks.ts";
import { markedWork } from "../../model/work.ts";
import {
  agentsIn,
  ago,
  compareText,
  displayName,
  hostOf,
  place,
  qualified,
  stateWord,
} from "../../model/present.ts";
import {
  factsMatch,
  labelFacts,
  searchFacts,
  searchMatches,
  searchNames,
} from "../../model/search.ts";

export type InboxRow = {
  agent: Agent;
  // session is the visible session showing the agent's pane, if any.
  session?: Session;
  /** Its state facet, or PINNED. */
  section: string;
  // address names the agent to the daemon, qualified with its host.
  address: string;
  /** Work only the session's checkout has, once no agent is working there. */
  onlyHere: readonly string[];
};

/** The section of agents a person pinned, whatever their state. */
export const PINNED = "pinned";

export function inboxRowName(row: InboxRow): string {
  return row.session ? displayName(row.session.name) : "no session shows it";
}

export function filterInbox(
  rows: readonly InboxRow[],
  query: string,
): readonly InboxRow[] {
  if (!query) {
    return rows;
  }

  return rows.filter((row) => rowMatches(row, query));
}

function rowMatches({ agent, address, session }: InboxRow, query: string) {
  return (
    searchMatches(
      query,
      agent.kind,
      address,
      ...(session ? searchNames(session) : []),
    ) ||
    factsMatch(query, [
      ...labelFacts(agent.labels),
      ...(session ? searchFacts(session) : []),
    ])
  );
}

export function bulkMarks(
  rows: readonly InboxRow[],
  action: "seen" | "settle",
): MarkParams[] {
  const marks: MarkParams[] = [];

  for (const { agent, address } of rows) {
    const attention = agent.attention;

    if (!attention?.returned_at) {
      continue;
    }

    if (
      seenOnOpen(agent, address) ||
      (action === "settle" && attention.status === Attention.idle)
    ) {
      marks.push({ agent: address, action, through: attention.returned_at });
    }
  }

  return marks;
}

/** What the agent needs from a person: its state facet. */
export function sectionOf(agent: Agent): string {
  return agent.facets?.state?.[0] ?? "";
}

function returned(agent: Agent): number {
  return Date.parse(agent.attention?.returned_at ?? agent.since) || 0;
}

/** The row's agent's facet values with those of the session showing it. */
export function rowFacets(row: InboxRow): FacetValues {
  return mergeFacets(row.agent.facets, row.session?.facets);
}

export function inbox(list: SessionList): InboxRow[] {
  const sessionOf = place(list.all.filter((session) => !session.hidden));

  const rows = list.agents.map((agent) => {
    const session = sessionOf(agent);

    return {
      agent,
      session,
      section: agent.attention?.pinned ? PINNED : sectionOf(agent),
      address: qualified(hostOf(agent.host), agent.id),
      onlyHere: session
        ? markedWork(
            session,
            agentsIn(session.host, session.windows, list.agents),
          )
        : [],
    };
  });

  const { pinned = [], others = [] } = Object.groupBy(rows, (row) =>
    row.section === PINNED ? "pinned" : "others",
  );

  const recent = others.toSorted(
    (a, b) =>
      returned(b.agent) - returned(a.agent) ||
      compareText(a.address, b.address),
  );

  const name = (row: InboxRow) => (row.session?.name ?? "").toLowerCase();

  return [
    // By name, so that a pinned agent stays where it is as it works.
    ...pinned.toSorted(
      (a, b) =>
        compareText(name(a), name(b)) || compareText(a.address, b.address),
    ),
    // The state facet's definition holds the other sections' reading order.
    ...facets(list.facets)
      .group(recent, (row) => row.agent.facets ?? {}, "state")
      .flatMap((section) => section.rows),
  ];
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
      return {
        text:
          attention.reason === "failed"
            ? "its turn failed"
            : stateWord(row.agent),
        age,
      };
    case Attention.unread:
      return {
        text: attention.reason === "exited" ? "exited" : "finished",
        age,
      };
    case Attention.working:
      return { text: "working", age };
    case Attention.snoozed: {
      const until = attention.snoozed_until
        ? new Date(attention.snoozed_until)
        : undefined;

      return {
        text: until
          ? `snoozed until ${until.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`
          : "snoozed",
        age: "",
      };
    }

    case Attention.settled:
      return { text: "settled", age: "" };
  }

  return { text: "idle", age };
}
