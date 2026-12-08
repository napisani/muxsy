import { useState } from "react";
import { Method, markResultSchema, type Agent } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { marksFor, type Mark } from "../../model/marks.ts";
import styles from "./Marks.module.css";

// Marks are the inbox marks a person makes on an agent: seen, settle, snooze
// and pin, each undone by the same button. The list's next change shows the
// mark; until then the buttons wait.
export function Marks({ agent, address }: { agent: Agent; address: string }) {
  const store = useDaemonStore();
  const now = useNow();
  const [pending, setPending] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const marks = marksFor(agent, address, now);
  if (marks.length === 0) {
    return null;
  }
  async function make(mark: Mark) {
    setPending(mark.kind);
    setProblem(undefined);
    try {
      await store.call(Method.mark, mark.params, markResultSchema);
    } catch (error) {
      setProblem(`Could not ${mark.label.toLowerCase()}: ${error instanceof Error ? error.message : String(error)}`);
    } finally {
      setPending(undefined);
    }
  }
  return (
    <div className={styles.marks} role="group" aria-label="Inbox marks">
      {marks.map((mark) => (
        <button key={mark.kind} type="button" disabled={pending !== undefined} aria-busy={pending === mark.kind} onClick={() => void make(mark)}>
          {mark.kind === "pin" ? "📌 " : ""}
          {mark.label}
        </button>
      ))}
      {problem ? <p className={styles.problem} role="alert">{problem}</p> : null}
    </div>
  );
}
