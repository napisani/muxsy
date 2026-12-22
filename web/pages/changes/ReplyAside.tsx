import { LastReply } from "../../components/AgentPanel/LastReply.tsx";
import { useLastReply } from "../../components/AgentPanel/useLastReply.ts";
import type { SessionAlongside } from "./alongside.ts";
import styles from "./ChangesPage.module.css";

type AsideProps = { name: string; view: "changes" | "files" };

/** Nothing without an agent to show, so a page can render it unconditionally. */
export function ReplyAside({ agent, ...rest }: AsideProps & { agent?: string }) {
  return agent ? <AgentReply agent={agent} {...rest} /> : null;
}

function AgentReply({ agent, name, view }: AsideProps & { agent: string }) {
  const { reply, retry } = useLastReply(agent, true);

  const missing = reply.state === "error" ? <>Could not read the last reply. <button type="button" onClick={retry}>Retry</button></> : "No last reply to show.";

  return <aside className={styles.session} aria-label={`Session alongside ${view}`}>
    <h2>{name}</h2>
    <LastReply address={agent} text={reply.state === "ready" ? reply.data : ""} empty={<p className={styles.note}>{reply.state === "loading" ? "Reading the last reply…" : missing}</p>} />
  </aside>;
}

export function AlongsideButton({ shown, wide, agent }: { shown: SessionAlongside; wide: boolean; agent?: string }) {
  if (!wide || !agent) {
    return null;
  }

  return <button type="button" aria-pressed={shown.on} onClick={shown.toggle}>Session alongside</button>;
}
