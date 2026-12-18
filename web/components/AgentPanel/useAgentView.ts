import { Effect } from "effect";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";

export type AgentViewMode = "terminal" | "text";

export type AgentViewSurface = "inbox" | "sessions";

export function useAgentView(surface: AgentViewSurface) {
  const store = useDaemonStore();
  const { settings } = useDaemon();
  const key = surface === "inbox" ? "inbox_view" : "view";
  const saved = settings[key];
  const fallback = surface === "inbox" ? "text" : "terminal";
  const mode: AgentViewMode = saved === "text" || saved === "terminal" ? saved : fallback;
  const run = useRunEffect();

  return { mode, select: (value: AgentViewMode) => run(store.setSetting(key, value).pipe(Effect.ignore)) };
}
