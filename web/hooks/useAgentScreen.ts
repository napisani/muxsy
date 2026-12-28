import { Effect } from "effect";
import { Method, readResultSchema } from "../api/contracts.ts";
import { parseScreen, tidy, type Line } from "../model/screen.ts";
import { useDaemonStore } from "./useDaemon.ts";
import { usePoll, type Polled } from "./usePoll.ts";

export type AgentScreen = { lines: Line[]; hash: string };

// The screen redraws as the picker's preview does.
const REFRESH_MS = 1500;

// useAgentScreen reads an agent's visible screen with its colors, and the hash
// that names it, for answering only what was seen.
export function useAgentScreen(
  address: string,
  active = true,
  since = "",
): Polled<AgentScreen> {
  const store = useDaemonStore();

  return usePoll(
    `screen ${address} ${since}`,
    () =>
      store
        .call(Method.read, { agent: address, colors: true }, readResultSchema)
        .pipe(
          Effect.map((result) => ({
            lines: tidy(parseScreen(result.screen ?? "")),
            hash: result.screen_hash ?? "",
          })),
        ),
    REFRESH_MS,
    active,
  );
}
