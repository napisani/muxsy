import { useSyncExternalStore } from "react";

// WIDE is where the list and what is open sit side by side; it matches the
// stylesheets' breakpoint.
const WIDE = "(min-width: 768px)";

function subscribe(listener: () => void): () => void {
  const query = matchMedia(WIDE);
  query.addEventListener("change", listener);
  return () => query.removeEventListener("change", listener);
}

export function useWide(): boolean {
  return useSyncExternalStore(subscribe, () => matchMedia(WIDE).matches);
}
