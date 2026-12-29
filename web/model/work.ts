// What a session's checkout holds that others may not have, in words.
import type { Agent, Session, Work } from "../api/contracts.ts";
import { AgentState } from "./present.ts";

function count(amount: number, one: string, many = `${one}s`): string {
  return `${amount} ${amount === 1 ? one : many}`;
}

/** The work only this checkout has, or nothing. */
export function onlyHere(work: Work | undefined): string[] {
  const { uncommitted = 0, ahead = 0 } = work ?? {};

  return [
    uncommitted ? `${count(uncommitted, "file")} edited` : "",
    ahead ? `${count(ahead, "commit")} not pushed` : "",
  ].filter(Boolean);
}

/** What the chip says of the same. */
export function shortWork(work: Work | undefined) {
  const { uncommitted = 0, ahead = 0 } = work ?? {};

  return {
    ahead: ahead ? `↑${ahead}` : undefined,
    edits: uncommitted ? count(uncommitted, "edit") : undefined,
  };
}

export function behindBase(work: Work | undefined): string | undefined {
  return work?.behind ? count(work.behind, "commit") : undefined;
}

/** What a list row marks: nothing while an agent is at work there, since it always has edits. */
export function markedWork(session: Session, own: readonly Agent[]): string[] {
  return own.some((agent) => agent.state === AgentState.working)
    ? []
    : onlyHere(session.metadata.work);
}
