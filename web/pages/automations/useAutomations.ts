import { Effect } from "effect";
import { useEffect, useState } from "react";
import {
  Method,
  automationListSchema,
  type Automation,
} from "../../api/contracts.ts";
import { mountEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

export type Listed =
  | { state: "loading" }
  | {
      state: "ready";
      automations: readonly Automation[];
      warnings: readonly string[];
    }
  | { state: "error"; problem: string };

// useAutomations lists every host's automations, again on each change the
// daemon reports and when asked.
export function useAutomations(): [Listed, () => void] {
  const store = useDaemonStore();
  const { automations: changes, connection } = useDaemon();
  const [listed, setListed] = useState<Listed>({ state: "loading" });
  const [asked, setAsked] = useState(0);
  const live = connection.state === "live";
  useEffect(() => {
    if (!live) {
      return;
    }

    return mountEffect(
      store.call(Method.automations, {}, automationListSchema).pipe(
        Effect.match({
          onSuccess: (list) =>
            setListed({
              state: "ready",
              automations: list.automations,
              warnings: list.warnings,
            }),
          onFailure: ({ message }) =>
            setListed({ state: "error", problem: message }),
        }),
      ),
    );
  }, [store, changes, asked, live]);

  return [listed, () => setAsked((count) => count + 1)];
}
