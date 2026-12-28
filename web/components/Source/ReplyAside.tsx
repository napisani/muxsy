import { LastReply } from "../AgentPanel/LastReply.tsx";
import { useLastReply } from "../AgentPanel/useLastReply.ts";
import styles from "./ReplyAside.module.css";

/** The agent's last reply, beside another view of its session. */
export function ReplyAside({ agent }: { agent: string }) {
  const { reply, retry } = useLastReply(agent, true);

  const missing =
    reply.state === "error" ? (
      <>
        Could not read the last reply.{" "}
        <button type="button" onClick={retry}>
          Retry
        </button>
      </>
    ) : (
      "No last reply to show."
    );

  return (
    <aside className={styles.session} aria-label="Session alongside">
      <LastReply
        address={agent}
        text={reply.state === "ready" ? reply.data : ""}
        empty={
          <p className={styles.note}>
            {reply.state === "loading" ? "Reading the last reply…" : missing}
          </p>
        }
      />
    </aside>
  );
}
