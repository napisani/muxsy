// A SessionList kept current by a subscription's events, as
// api/apiclient/mirror.go keeps it for the Go clients.
import { compareText } from "../model/compare-text.ts";
import type {
  DaemonEvent,
  SessionList,
  subscribeResultSchema,
} from "./contracts.ts";
import { Event } from "./event-names.ts";

export function eventOrder(
  cursor: number,
  next: number,
): "stale" | "next" | "gap" {
  if (next <= cursor) {
    return "stale";
  }

  return next === cursor + 1 ? "next" : "gap";
}

/** Install a snapshot or resume the same daemon's existing mirror, then fold its batch. */
export function synchronizeMirror(
  previous: Mirror | undefined,
  generation: string | undefined,
  subscribed: typeof subscribeResultSchema.Type,
): Mirror | undefined {
  const mirror = subscribed.list
    ? new Mirror(subscribed.list, subscribed.seq)
    : previous;

  if (!mirror || (!subscribed.list && subscribed.generation !== generation)) {
    return undefined;
  }

  let cursor = mirror.seq;

  for (const event of subscribed.events) {
    if (eventOrder(cursor, event.seq) === "gap") {
      return undefined;
    }

    cursor = Math.max(cursor, event.seq);
  }

  if (cursor < subscribed.seq) {
    return undefined;
  }

  for (const event of subscribed.events) {
    mirror.apply(event);
  }

  return mirror;
}

export class Mirror {
  #list: SessionList;
  #seq: number;

  constructor(list: SessionList, seq: number) {
    this.#list = { ...list, all: [...list.all] };
    this.#seq = seq;
  }

  get seq(): number {
    return this.#seq;
  }

  get list(): SessionList {
    return this.#list;
  }

  // apply folds event in, ignoring one already applied, and reports whether
  // the list changed. The list is replaced, never mutated, so a React
  // snapshot taken before stays as it was.
  apply(event: DaemonEvent): boolean {
    if (event.seq <= this.#seq) {
      return false;
    }

    this.#seq = event.seq;
    const list = this.#list;

    switch (event.type) {
      case Event.sessionAdded:
      case Event.sessionChanged:
      case Event.sessionRemoved: {
        const changed = event.session;

        if (!changed) {
          return false;
        }

        const all = list.all.filter(
          (session) =>
            session.host !== changed.host ||
            session.short_id !== changed.short_id,
        );

        if (event.type !== Event.sessionRemoved) {
          all.push(changed);
        }

        this.#list = { ...list, all };

        return true;
      }

      case Event.listChanged: {
        if (!event.list) {
          return false;
        }

        // The list's own fields are this host's; its rows and the other
        // hosts' states and agents come in their own events.
        const remote = list.agents.filter((agent) => agent.host);
        this.#list = {
          ...event.list,
          all: list.all,
          host_states: list.host_states,
          agents: [...event.list.agents, ...remote],
        };

        return true;
      }

      case Event.hostChanged:
      case Event.hostRemoved: {
        const state =
          event.list?.host_states.length === 1
            ? event.list.host_states[0]
            : undefined;

        if (!event.list || !state) {
          return false;
        }

        const states = list.host_states.filter(
          (held) => held.name !== state.name,
        );

        const agents = list.agents.filter((agent) => agent.host !== state.name);

        if (event.type === Event.hostRemoved) {
          this.#list = {
            ...list,
            host_states: states,
            agents,
            all: list.all.filter((session) => session.host !== state.name),
          };

          return true;
        }

        states.push(state);
        states.sort((a, b) => compareText(a.name, b.name));

        // A host's rows are as fresh as its link.
        const all = list.all.map((session) =>
          session.host === state.name
            ? {
                ...session,
                freshness: state.freshness,
                scanned_at: state.scanned_at,
              }
            : session,
        );

        this.#list = {
          ...list,
          host_states: states,
          agents: [...agents, ...event.list.agents],
          all,
        };

        return true;
      }
    }

    return false;
  }
}
