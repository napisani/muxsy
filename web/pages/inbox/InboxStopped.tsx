import { useState } from "react";
import { StoppedAgents } from "../../components/StoppedAgents/StoppedAgents.tsx";
import { useDaemon } from "../../hooks/useDaemon.ts";
import {
  stoppedHosts,
  useStoppedAgents,
} from "../../hooks/useStoppedAgents.ts";
import styles from "./InboxPage.module.css";

/** Agents whose runs ended, read only while the section is open. */
export function InboxStopped() {
  const { list } = useDaemon();
  const [open, setOpen] = useState(false);
  const stopped = useStoppedAgents(stoppedHosts(list), open);
  const data = stopped.state === "ready" ? stopped.data : undefined;

  return (
    <details
      className={styles.stopped}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>Stopped agents</summary>
      {data && data.agents.length > 0 ? (
        <StoppedAgents agents={data.agents} />
      ) : null}
      {data && data.agents.length === 0 && data.failed.length === 0 ? (
        <p className={styles.empty}>No agent stopped in the last 7 days.</p>
      ) : null}
      {data?.failed.map(({ host, problem }) => (
        <p key={host} className={styles.empty} role="status">
          Could not read {host === "local" ? "this host" : host}: {problem}.
          Retrying.
        </p>
      ))}
      {stopped.state === "loading" && open ? (
        <p className={styles.empty} role="status">
          Reading stopped agents…
        </p>
      ) : null}
      {stopped.state === "error" ? (
        <p className={styles.empty} role="status">
          {stopped.problem}
        </p>
      ) : null}
    </details>
  );
}
