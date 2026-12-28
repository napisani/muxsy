import { useAtomRef } from "@effect/atom-react";
import { createContext, useContext } from "react";
import type { DaemonSnapshot, DaemonStore } from "../api/daemonStore.ts";

/** The bundled app and the deterministic preview share this daemon capability. */
export type WebDaemon = Pick<
  DaemonStore,
  "snapshotRef" | "call" | "setSetting" | "pairWith" | "ticket"
> &
  Partial<Pick<DaemonStore, "deferReload">>;

export const DaemonContext = createContext<WebDaemon | null>(null);

export function useDaemonStore(): WebDaemon {
  const store = useContext(DaemonContext);

  if (!store) {
    throw new Error("useDaemonStore needs a DaemonContext provider");
  }

  return store;
}

export function useDaemon(): DaemonSnapshot {
  return useAtomRef(useDaemonStore().snapshotRef);
}
