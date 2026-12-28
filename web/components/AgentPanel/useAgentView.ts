import { Effect } from "effect";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSessionChoice } from "../../hooks/useSessionLayout.ts";

export type AgentViewMode = "terminal" | "text";

export type AgentViewSurface = "inbox" | "sessions";

const isMode = (value: string | undefined): value is AgentViewMode =>
  value === "text" || value === "terminal";

/** Text or Terminal, kept for each session. One not opened before starts with the last choice made in the same list. */
export function useAgentView(
  surface: AgentViewSurface,
  session: string | undefined,
) {
  const store = useDaemonStore();
  const { settings } = useDaemon();
  const key = surface === "inbox" ? "inbox_view" : "view";
  const fallback = surface === "inbox" ? "text" : "terminal";
  const [chosen, choose] = useSessionChoice(session, key);
  const mode = [chosen, settings[key]].find(isMode) ?? fallback;
  const run = useRunEffect();

  return {
    key,
    mode,
    select: (value: AgentViewMode) => {
      choose(value);
      run(store.setSetting(key, value).pipe(Effect.ignore));
    },
  };
}
