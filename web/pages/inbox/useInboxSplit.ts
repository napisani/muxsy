import { useMediaQuery } from "../../hooks/useWide.ts";

export function useInboxSplit(): boolean {
  return useMediaQuery("(min-width: 50rem) and (min-height: 32rem)");
}
