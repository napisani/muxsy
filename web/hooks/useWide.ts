import { useMemo, useSyncExternalStore } from "react";

// WIDE is where the list and what is open sit side by side; it matches the
// stylesheets' breakpoint.
const WIDE = "(min-width: 768px)";

export function useMediaQuery(condition: string): boolean {
  const media = useMemo(() => matchMedia(condition), [condition]);

  const subscribe = useMemo(() => (listener: () => void) => {
    media.addEventListener("change", listener);

    return () => media.removeEventListener("change", listener);
  }, [media]);

  return useSyncExternalStore(subscribe, () => media.matches);
}

export function useWide(): boolean {
  return useMediaQuery(WIDE);
}
