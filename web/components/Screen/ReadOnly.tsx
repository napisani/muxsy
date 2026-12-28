import { LOCAL_HOST } from "../../api/contracts.ts";
import styles from "./Screen.module.css";

/** Says that a polled screen takes no typing, and what to do instead. */
export function ReadOnly({
  host,
  onMessage,
}: {
  host: string;
  onMessage?: () => void;
}) {
  return (
    <p className={styles.readOnly} role="note">
      <span>
        Read-only.{" "}
        {host === LOCAL_HOST
          ? "This host does not stream its terminals."
          : `To type in this terminal, open muxsy on ${host}.`}
      </span>
      {onMessage ? (
        <button type="button" onClick={onMessage}>
          Message the agent
        </button>
      ) : null}
    </p>
  );
}
