import { Effect } from "effect";
import { useId, useState } from "react";
import { Method, markResultSchema, type Agent } from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { marksFor, type Mark } from "../../model/marks.ts";
import styles from "./Marks.module.css";

/** What each mark does to the agent's place in the Inbox, by its action. */
const effects = new Map([
  ["settle", "hide until its state changes"],
  ["unsettle", "show in Inbox again"],
  ["snooze", "or until it asks"],
  ["unsnooze", "show in Inbox again"],
  ["pin", "keep at the top"],
  ["unpin", "back to its section"],
]);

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
          aria-labelledby={`${id}-${mark.kind}`}
          aria-describedby={`${id}-${mark.kind}-effect`}
          disabled={pending !== undefined}
          aria-busy={pending === mark.kind}
          onClick={() => make(mark)}
        >
          <span id={`${id}-${mark.kind}`}>{mark.label}</span>
          <small id={`${id}-${mark.kind}-effect`}>
            {effects.get(mark.params.action)}
          </small>
        </button>
      ))}
      <p className={styles.help}>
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
