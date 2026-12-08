import { Method, readResultSchema } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { usePoll, type Polled } from "../../hooks/usePoll.ts";

// The picker reads an agent's last reply from its session file this often.
const REFRESH_MS = 2000;

export function useLastReply(address: string, active: boolean): Polled<string> {
  const store = useDaemonStore();
  return usePoll(`reply ${address}`, async () => {
    const result = await store.call(Method.read, { agent: address, last_reply: true }, readResultSchema);
    return result.reply ?? "";
  }, REFRESH_MS, active);
}
