import { Effect } from "effect";
import { useCallback } from "react";
import type { Choice } from "../model/choices.ts";
import { useRunEffect } from "./effectTasks.ts";
import { useDaemon, useDaemonStore } from "./useDaemon.ts";
import { rememberLayout, useSessionLayouts } from "./useSessionLayout.ts";

const known = <T>(choice: Choice<T>, text: string | undefined) =>
  text === undefined ? undefined : choice.read(text);

/** What is chosen, for session where each has its own. */
export function useChoice<T>(choice: Choice<T>, session?: string) {
  const store = useDaemonStore();
  const { settings } = useDaemon();
  const layouts = useSessionLayouts();
  const run = useRunEffect();
  const { key, reach } = choice;

  const own =
    session && reach !== "all"
      ? known(choice, layouts[session]?.[key])
      : undefined;

  const shared = reach === "session" ? undefined : known(choice, settings[key]);

  /** Holds here at once; fails when the daemon could not remember it. */
  const save = (value: T) =>
    Effect.suspend(() => {
      if (session) {
        leaveOn(session, choice, value);
      }

      return reach === "session"
        ? Effect.void
        : store.setSetting(key, choice.write(value));
    });

  return {
    choice,
    value: own ?? shared ?? choice.initially,
    save,
    choose: (value: T) => run(save(value).pipe(Effect.ignore)),
  };
}

export type Chosen<T> = ReturnType<typeof useChoice<T>>;

/** Keeps what session shows as its own, so that a choice made in another leaves it as it was. */
export function leaveOn<T>(session: string, choice: Choice<T>, value: T): void {
  if (choice.reach !== "all") {
    rememberLayout(session, { [choice.key]: choice.write(value) });
  }
}

/** What any session was left on, for a list of them. */
export function useLeftOn<T>(choice: Choice<T>) {
  const layouts = useSessionLayouts();

  return useCallback(
    (session: string) => known(choice, layouts[session]?.[choice.key]),
    [choice, layouts],
  );
}
