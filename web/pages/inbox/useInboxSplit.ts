import { TABLET, useMediaQuery } from "../../hooks/useWide.ts";

export function useInboxSplit(): boolean {
  return useMediaQuery(TABLET);
}
