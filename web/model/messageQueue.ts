import { Effect, Schedule } from "effect";
import { AtomRef } from "effect/reactivity";
import {
  ErrorCode,
  Method,
  queueSchema,
  RpcError,
  sendSchema,
  type Send,
} from "../api/contracts.ts";
import type { WebDaemon } from "../hooks/useDaemon.ts";

type Queues = ReadonlyMap<string, readonly Send[]>;

/** What a message was sent from: a widget of the agent's Session, or anything else by name. */
export type SentFrom = { widget?: string; via?: string; wake?: boolean };

/**
 * Every agent's queue, as this page last read it. The daemon owns the queue:
 * the message box, widgets, plugins, other agents and automations all wait in it.
 */
export function createMessageQueue(store: WebDaemon) {
  const watched = new Map<string, number>();
  const state: AtomRef.AtomRef<Queues> = AtomRef.make<Queues>(new Map());

  const shown = (address: string) => state.value.get(address) ?? [];

  function show(address: string, sends: readonly Send[]) {
    // Each poll decodes new objects; the same queue must not redraw the page.
    if (JSON.stringify(shown(address)) !== JSON.stringify(sends)) {
      state.update((all) => new Map(all).set(address, sends));
    }
  }

  const read = (address: string) =>
    store.call(Method.queue, { agent: address }, queueSchema, 10_000).pipe(
      Effect.match({
        onSuccess: ({ sends }) => show(address, sends),
        onFailure: (error) => {
          // The daemon knows neither the agent nor a message for it. After any other failure the last reading stands.
          if (
            error instanceof RpcError &&
            error.code === ErrorCode.invalidParams
          ) {
            show(address, []);
          }
        },
      }),
    );

  return {
    state,
    read,
    holds: (id: string) =>
      [...state.value.values()].some((sends) =>
        sends.some((send) => send.id === id),
      ),
    /** Keeps an agent's queue read until released. One that holds messages is read anyway. */
    watch(address: string) {
      watched.set(address, (watched.get(address) ?? 0) + 1);

      return () => {
        const left = (watched.get(address) ?? 1) - 1;

        if (left) {
          watched.set(address, left);
        } else {
          watched.delete(address);
        }
      };
    },
    poll: Effect.suspend(() => {
      const holding = [...state.value].flatMap(([address, sends]) =>
        sends.length ? [address] : [],
      );

      return Effect.forEach(new Set([...watched.keys(), ...holding]), read, {
        concurrency: "unbounded",
        discard: true,
      });
    }).pipe(Effect.repeat(Schedule.spaced(1000)), Effect.asVoid),
    enqueue: (address: string, text: string, from?: SentFrom) =>
      store
        .call(Method.send, { agent: address, text, ...from }, sendSchema)
        .pipe(
          Effect.tap((send) =>
            Effect.sync(() =>
              show(address, [
                ...shown(address).filter(({ id }) => id !== send.id),
                send,
              ]),
            ),
          ),
        ),
    remove: (address: string, id: string) =>
      store.call(Method.unsend, { send: id }, sendSchema, 10_000).pipe(
        Effect.tap(() =>
          Effect.sync(() =>
            show(
              address,
              shown(address).filter((send) => send.id !== id),
            ),
          ),
        ),
        Effect.ensuring(read(address)),
      ),
  };
}

export type MessageQueue = ReturnType<typeof createMessageQueue>;
