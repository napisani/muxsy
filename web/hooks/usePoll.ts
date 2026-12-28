import { useAtomRef } from "@effect/atom-react";
import { Effect, Schedule } from "effect";
import { AtomRef } from "effect/reactivity";
import { useEffect, useEffectEvent, useState } from "react";
import { mountEffect } from "./effectTasks.ts";

export type Polled<T> =
  | { state: "loading" }
  | { state: "error"; problem: string }
  | { state: "ready"; data: T };

type Held<T> = { key: string; polled: Polled<T> };

/** Reads sequentially and restarts when the selected resource changes. */
export function usePoll<T, E extends { message: string }>(
  key: string,
  read: () => Effect.Effect<T, E>,
  intervalMs: number,
  active = true,
): Polled<T> {
  const [result] = useState(() =>
    AtomRef.make<Held<T>>({ key, polled: { state: "loading" } }),
  );

  const held = useAtomRef(result);
  const onRead = useEffectEvent(read);

  useEffect(() => {
    if (!active) {
      return;
    }

    return mountEffect(
      Effect.suspend(onRead).pipe(
        Effect.match({
          onSuccess: (data) =>
            result.set({ key, polled: { state: "ready", data } }),
          onFailure: ({ message }) =>
            result.set({ key, polled: { state: "error", problem: message } }),
        }),
        Effect.repeat(Schedule.spaced(intervalMs)),
        Effect.asVoid,
      ),
    );
  }, [key, intervalMs, active, result]);

  return held.key === key && active ? held.polled : { state: "loading" };
}
