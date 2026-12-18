// A row's lamp: what its agent, or the most pressing of a session's agents,
// needs from a person. The inbox's sections and the lamps say the same thing.
import type { Agent } from "../api/contracts.ts";
import { AgentState, asking } from "./present.ts";

export type Lamp = "ask" | "fail" | "work" | "done" | "off";

export const Attention = {
  needsYou: "needs_you",
  unread: "unread",
  working: "working",
  idle: "idle",
  snoozed: "snoozed",
  settled: "settled",
} as const;

// lampOf an agent: amber when it asks, red when its turn failed, a ring while
// it works, green when it finished and is unread, dark otherwise.
export function lampOf(agent: Agent): Lamp {
  const attention = agent.attention;

  if (!attention) {
    if (asking(agent)) {
      return "ask";
    }

    return agent.state === AgentState.working ? "work" : "off";
  }

  switch (attention.status) {
    case Attention.needsYou:
      return attention.reason === "failed" ? "fail" : "ask";
    case Attention.working:
      return "work";
    case Attention.unread:
      return "done";
  }

  return "off";
}
