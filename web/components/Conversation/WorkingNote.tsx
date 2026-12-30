import type { Agent } from "../../api/contracts.ts";
import { stateText } from "../../model/present.ts";
import { StateIcon } from "../StateIcon/StateIcon.tsx";
import styles from "./Conversation.module.css";

/** Says that the agent works on a turn its record does not have yet. */
export function WorkingNote({ agent }: { agent: Agent }) {
  return (
    <p className={styles.working} role="status">
      <StateIcon agent={agent} />
      {agent.restored ? stateText(agent) : "Working"}
    </p>
  );
}
