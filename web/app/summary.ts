import type { SessionList } from "../api/contracts.ts";
import { Freshness } from "../api/contracts.ts";
import { Attention } from "../model/lamp.ts";
import { sectionOf } from "../pages/inbox/inbox.ts";

export type Summary = {
  agents: number;
  needsYou: number;
  working: number;
  unread: number;
  hosts: { name: string; down: boolean; problem?: string }[];
};

// summarize is the header's line: what every host's agents need, and which
// hosts' links are down.
export function summarize(list: SessionList | undefined, self: string | undefined): Summary {
  const counts = { needsYou: 0, working: 0, unread: 0 };

  for (const agent of list?.agents ?? []) {
    const section = sectionOf(agent);

    if (section === Attention.needsYou) {
      counts.needsYou++;
    } else if (section === Attention.working) {
      counts.working++;
    } else if (section === Attention.unread) {
      counts.unread++;
    }
  }

  const hosts = [
    ...(self ? [{ name: self, down: false }] : []),
    ...(list?.host_states ?? []).map((state) => ({
      name: state.name,
      down: state.freshness !== Freshness.live,
      problem: state.error,
    })),
  ];

  return { agents: list?.agents.length ?? 0, ...counts, hosts };
}
