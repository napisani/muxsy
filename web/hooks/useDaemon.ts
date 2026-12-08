import { createContext, useContext, useSyncExternalStore } from "react";
import type { DaemonSnapshot, DaemonStore } from "../api/daemonStore.ts";

// The UI uses the same store contract in the daemon-free preview.
export type WebDaemon = Pick<DaemonStore, "subscribe" | "snapshot" | "call" | "setSetting" | "pairWith" | "ticket">;

export const DaemonContext = createContext<WebDaemon | null>(null);

export function useDaemonStore(): WebDaemon {
  const store = useContext(DaemonContext);
  if (!store) {
    throw new Error("useDaemonStore needs a DaemonContext provider");
  }
  return store;
}

// useDaemon is the connection, every host's list and this client's settings.
export function useDaemon(): DaemonSnapshot {
  const store = useDaemonStore();
  return useSyncExternalStore(store.subscribe, store.snapshot);
}
