import styles from "./AgentPanel.module.css";

/** The screen of an agent that waits on an answer, as plain text. */
export function WaitingPane({ text }: { text?: string }) {
  return text ? (
    <section className={styles.waitingPane} aria-label="Waiting pane">
      <h3>Waiting for your answer</h3>
      <p>{text}</p>
    </section>
  ) : null;
}
