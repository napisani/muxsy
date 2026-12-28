import { createContext, useContext, useLayoutEffect } from "react";
import type { Details } from "./capture.ts";

export const Reports = createContext<{
  open: () => void;
  parts: Set<() => Details>;
} | null>(null);

/** Collect dimensions when the person opens the report, not on every resize. */
export function useFeedbackDetails(collect: () => Details) {
  const parts = useContext(Reports)?.parts;

  useLayoutEffect(() => {
    parts?.add(collect);

    return () => {
      parts?.delete(collect);
    };
  }, [parts, collect]);
}
