import { useEffect, useState } from "react";
import { Method, automationListSchema, type Automation } from "../../api/contracts.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

export type Listed = { state: "loading" } | { state: "ready"; automations: Automation[]; warnings: string[] } | { state: "error"; problem: string };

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
    let current = true;
    store.call(Method.automations, {}, automationListSchema).then(
      (list) => current && setListed({ state: "ready", automations: list.automations.toSorted((a, b) => a.address.localeCompare(b.address)), warnings: list.warnings }),
      (error: Error) => current && setListed({ state: "error", problem: error.message }),
    );
    return () => {
      current = false;
    };
  }, [store, changes, asked, live]);
  return [listed, () => setAsked((count) => count + 1)];
}
