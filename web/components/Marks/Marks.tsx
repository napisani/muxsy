import { Effect } from "effect";
import { useId, useState } from "react";
import { Method, markResultSchema, type Agent } from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { marksFor, type Mark } from "../../model/marks.ts";
import styles from "./Marks.module.css";

// Marks are the inbox marks a person makes on an agent: settle, snooze
// and pin, each undone by the same button. The list's next change shows the
// mark; until then the buttons wait.
export function Marks({ agent, address }: { agent: Agent; address: string }) {
  const id = useId();
  const store = useDaemonStore();
  const run = useRunEffect();
  const now = useNow();
  const [pending, setPending] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const marks = marksFor(agent, address, now);

  if (!marks.length) {
    return null;
  }

  function make(mark: Mark) {
    setPending(mark.kind);
    setProblem(undefined);
    run(
      store.call(Method.mark, mark.params, markResultSchema).pipe(
        Effect.catch(({ message }) =>
          Effect.sync(() =>
            setProblem(`Could not ${mark.label.toLowerCase()}: ${message}`),
          ),
        ),
        Effect.ensuring(Effect.sync(() => setPending(undefined))),
        Effect.asVoid,
      ),
    );
  }

  return (
    <div className={styles.marks} role="group" aria-label="Agent marks">
      {marks.map((mark) => (
        <button
          key={mark.kind}
          type="button"
          aria-describedby={mark.kind === "settle" ? id : undefined}
          disabled={pending !== undefined}
          aria-busy={pending === mark.kind}
          onClick={() => make(mark)}
        >
          {mark.label}
        </button>
      ))}
      <p id={id} className={styles.help}>
        Settle hides this agent from Inbox until its state changes. It keeps
        running. Show snoozed or settled agents and choose Unsettle to bring it
        back.
      </p>
      {problem ? (
        <p className={styles.problem} role="alert">
          {problem}
        </p>
      ) : null}
    </div>
  );
}
