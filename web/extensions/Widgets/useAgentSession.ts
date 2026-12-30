import type { Agent } from "../../api/contracts.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { hostOf } from "../../model/present.ts";

/** The Session whose pane an agent runs in, which holds its widgets. */
export function useAgentSession(agent: Agent) {
  const { list } = useDaemon();
  const host = hostOf(agent.host);

  return list?.all.find(
    (item) =>
      !item.hidden &&
      item.host === host &&
      item.windows.some((window) =>
        window.panes.some((pane) => pane.id === agent.pane),
      ),
  );
}
