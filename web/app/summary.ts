import type { DaemonSnapshot } from "../api/daemonStore.ts";
import { Freshness } from "../api/contracts.ts";
import { Attention } from "../model/lamp.ts";
import { sectionOf } from "../pages/inbox/inbox.ts";

export type Summary = {
  agents: number;
  needsYou: number;
  working: number;
  unread: number;
  hosts: {
    name: string;
    serving?: boolean;
    status: "online" | "offline" | "unknown";
    problem?: string;
    /** When a host that is down last answered, if it ever did. */
    answered?: string;
  }[];
};

// summarize is the header's line: what every host's agents need, and which
// hosts' links are down.
export function summarize({ list, self, connection }: DaemonSnapshot): Summary {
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

  const live = connection.state === "live";
  const hosts: Summary["hosts"] = [];

  if (self) {
    hosts.push({
      name: self,
      serving: true,
      status: live ? "online" : "offline",
    });
  }

  for (const peer of list?.host_states ?? []) {
    const status = peer.freshness === Freshness.live ? "online" : "offline";

    hosts.push({
      name: peer.name,
      status: live ? status : "unknown",
      problem: live ? peer.error : undefined,
      answered: live && status === "offline" ? peer.scanned_at : undefined,
    });
  }

  return { agents: list?.agents.length ?? 0, ...counts, hosts };
}
