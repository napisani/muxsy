import { type ReactNode, useId, useState } from "react";
import { Method, markResultSchema, type Agent } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useMediaQuery } from "../../hooks/useWide.ts";
import { useNow } from "../../hooks/useNow.ts";
import { marksFor, type Mark } from "../../model/marks.ts";
import styles from "./Marks.module.css";

// Marks are the inbox marks a person makes on an agent: seen, settle, snooze
// and pin, each undone by the same button. The list's next change shows the
// mark; until then the buttons wait.
export function Marks({ agent, address, fork, inbox }: { agent: Agent; address: string; fork: ReactNode; inbox: boolean }) {
  const id = useId();
  const compact = useMediaQuery("(width < 50rem), (height < 32rem)");
  const store = useDaemonStore();
  const now = useNow();
  const [pending, setPending] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const marks = marksFor(agent, address, now);
  if (!marks.length && !fork) {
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
  const action = (mark: Mark) => (
    <button key={mark.kind} type="button" disabled={pending !== undefined} aria-busy={pending === mark.kind} onClick={() => void make(mark)}>
      {mark.label}
    </button>
  );
  const secondary = <>{marks.filter((mark) => mark.kind !== "seen").map(action)}{fork}</>;
  return (
    <div className={styles.marks} role="group" aria-label="Agent actions">
      {marks.filter((mark) => mark.kind === "seen").map(action)}
      {inbox && compact ? <>
        <button type="button" popoverTarget={id} aria-label="More agent actions">More</button>
        <div className={styles.menu} id={id} popover="auto">{secondary}</div>
      </> : secondary}
      {problem ? <p className={styles.problem} role="alert">{problem}</p> : null}
    </div>
  );
}
