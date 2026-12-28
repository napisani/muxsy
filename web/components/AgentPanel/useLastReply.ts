import { useState } from "react";
import { Effect } from "effect";
import { Method, readResultSchema } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { usePoll } from "../../hooks/usePoll.ts";

// The picker reads an agent's last reply from its session file this often.
const REFRESH_MS = 2000;

export function useLastReply(address: string, active: boolean) {
  const store = useDaemonStore();

  const [attempt, setAttempt] = useState(0);

  const reply = usePoll(
    `reply ${address} ${attempt}`,
    () =>
      store
        .call(
          Method.read,
          { agent: address, last_reply: true },
          readResultSchema,
        )
        .pipe(Effect.map((result) => result.reply ?? "")),
    REFRESH_MS,
    active,
  );

  return { reply, retry: () => setAttempt((value) => value + 1) };
}
