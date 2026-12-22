import type { Session } from "../../../api/contracts.ts";
import { StoppedAgents } from "../../../components/StoppedAgents/StoppedAgents.tsx";
import { useStoppedAgents } from "../../../hooks/useStoppedAgents.ts";
import styles from "./SessionPanel.module.css";

/** The session's agents whose runs ended, to resume in it. */
export function StoppedHere({ session }: { session: Session }) {
  const stopped = useStoppedAgents([session.host], true);
  const here = stopped.state === "ready" ? stopped.data.agents.filter((agent) => agent.session === session.short_id) : [];

  if (!here.length) {
    return null;
  }

  return (
    <section className={styles.stopped} aria-label="Stopped agents in this session">
      <h3>Stopped here</h3>
      <StoppedAgents agents={here} showSession={false} />
    </section>
  );
}
