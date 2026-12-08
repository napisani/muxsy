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
  return { mode, select: (value: AgentViewMode) => void store.setSetting(key, value).catch(() => {}) };
}
