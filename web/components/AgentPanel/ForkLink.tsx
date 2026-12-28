import type { Agent } from "../../api/contracts.ts";
import { href } from "../../app/route.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { hostOf, qualified } from "../../model/present.ts";

export function ForkLink({ agent }: { agent: Agent }) {
  const { list } = useDaemon();
  const host = hostOf(agent.host);

  return hostCapabilities(list, host)?.agent_launch === false ? null : (
    <a href={href("fork", qualified(host, agent.id))}>Fork…</a>
  );
}
