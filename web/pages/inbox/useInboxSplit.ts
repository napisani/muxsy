import { useSyncExternalStore } from "react";

// Fits a 17rem list beside a 39rem detail; keep the Inbox CSS in sync.
const SPLIT = "(min-width: 56rem)";

function subscribe(listener: () => void): () => void {
  const query = matchMedia(SPLIT);
  query.addEventListener("change", listener);
  return () => query.removeEventListener("change", listener);
}

export function useInboxSplit(): boolean {
  return useSyncExternalStore(subscribe, () => matchMedia(SPLIT).matches);
}
