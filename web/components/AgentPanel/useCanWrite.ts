import type { Agent } from "../../api/contracts.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { AgentState, hostOf } from "../../model/present.ts";

/** Whether an agent takes messages, or answers while it asks something. */
export function useCanWrite(agent: Agent) {
  const { list } = useDaemon();
  const policy = hostCapabilities(list, hostOf(agent.host));
  const live = agent.state !== AgentState.exited;

  return {
    message: live && policy?.agent_send !== false,
    answer: live && policy?.agent_answer !== false,
  };
}
