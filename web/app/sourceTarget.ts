import { Option, Schema } from "effect";
import {
  comparisonSchema,
  type Agent,
  type Comparison,
  type Session,
  type SessionList,
} from "../api/contracts.ts";
import type { Draft, Drafts } from "../components/Annotations/draftContext.ts";
import { hostCapabilities } from "../model/capabilities.ts";
import {
  AgentState,
  asking,
  hostOf,
  qualified,
  sessionKey,
} from "../model/present.ts";
import {
  href,
  routeOf,
  sourceHref,
  viewHref,
  type Route,
  type SourceTarget,
} from "./route-fragment.ts";

const comparisonOf = Schema.decodeUnknownOption(comparisonSchema);

type Recipient =
  | { kind: "none" }
  | { kind: "asking" | "send" | "readOnly"; address: string; agent: Agent };

type Recovery = readonly [string, Draft][];

export type ResolvedSource =
  | { kind: "loading" }
  | { kind: "unavailable"; session?: Session; recovery: Recovery }
  | {
      kind: "unknownComparison";
      session: Session;
      pane: string;
      worktree: string;
    }
  | {
      kind: "ready";
      target: SourceTarget & { comparison: Comparison };
      session: Session;
      back: string;
      recipient: Recipient;
      recovery: Recovery;
    };

function recipientFor(
  list: SessionList,
  session: Session,
  target: SourceTarget,
): Recipient {
  const live = session.windows.some((window) =>
    window.panes.some((pane) => pane.id === target.pane && !pane.dead),
  );

  const agent = live
    ? list.agents.find(
        (item) =>
          hostOf(item.host) === session.host &&
          item.pane === target.pane &&
          item.state !== AgentState.exited &&
          (!target.fromAgent ||
            qualified(item.host, item.id) === target.fromAgent),
      )
    : undefined;

  if (!agent) {
    return { kind: "none" };
  }

  const address = qualified(agent.host, agent.id);

  if (hostCapabilities(list, session.host)?.agent_send === false) {
    return { kind: "readOnly", agent, address };
  }

  return { kind: asking(agent) ? "asking" : "send", agent, address };
}

function recover(
  route: Route,
  drafts: Drafts["drafts"],
  recipient?: string,
): Recovery {
  return [...drafts].filter(
    ([address, draft]) =>
      address !== recipient &&
      (!route.fromAgent || route.fromAgent === address) &&
      draft.annotations.some(({ anchor }) => {
        if (anchor.kind === "text") {
          return false;
        }

        const source = routeOf(anchor.href);

        return source.selected === route.selected && source.pane === route.pane;
      }),
  );
}

/** The link back to a view a session was left on, for the agent whose row it is, or nothing once the view or its pane is gone. */
export function resumeHref(
  left: string,
  session: Session,
  views: Pick<ReadonlyMap<string, unknown>, "has">,
  agent?: { pane: string; fromAgent: string },
): string | undefined {
  const route = routeOf(left);
  const id = route.extension ?? `muxsy.${route.view}`;
  const pane = agent?.pane ?? route.pane;

  if (
    !pane ||
    !views.has(id) ||
    !session.windows.some((window) =>
      window.panes.some((candidate) => candidate.id === pane),
    )
  ) {
    return undefined;
  }

  const target = {
    session: sessionKey(session),
    pane,
    fromAgent: agent?.fromAgent,
    comparison: Option.getOrUndefined(comparisonOf(route.comparison)),
  };

  // Changes keeps its own open file, which may no longer be the one the link named.
  return route.view === "files"
    ? sourceHref("files", target, route.path, route.line)
    : viewHref(id, target);
}

/** A link to a run must never acquire the new occupant of the same pane. */
export function resolveSource(
  route: Route,
  list: SessionList | undefined,
  drafts: Drafts["drafts"],
): ResolvedSource {
  if (!list) {
    return { kind: "loading" };
  }

  const { selected, pane, fromAgent } = route;

  const session = list.all.find(
    (item) => !item.hidden && sessionKey(item) === selected,
  );

  if (!session || !selected || !pane) {
    return { kind: "unavailable", session, recovery: recover(route, drafts) };
  }

  const target = { session: selected, pane, fromAgent };
  const mode = comparisonOf(route.comparison ?? "worktree");

  if (Option.isNone(mode)) {
    return {
      kind: "unknownComparison",
      session,
      pane,
      worktree: sourceHref("changes", target),
    };
  }

  const recipient = recipientFor(list, session, target);

  const window = session.windows.find((item) =>
    item.panes.some((candidate) => candidate.id === pane),
  );

  const back =
    fromAgent && recipient.kind !== "none"
      ? href("inbox", fromAgent)
      : href("sessions", selected, window?.id);

  const owner =
    recipient.kind === "send" || recipient.kind === "asking"
      ? recipient.address
      : undefined;

  return {
    kind: "ready",
    session,
    target: { ...target, comparison: mode.value },
    back,
    recipient,
    recovery: recover(route, drafts, owner),
  };
}
