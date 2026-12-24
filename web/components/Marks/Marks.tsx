import { Effect } from "effect";
import { type ReactNode, useId, useState } from "react";
import { Method, markResultSchema, type Agent } from "../../api/contracts.ts";
import { HelpButton } from "../../app/HelpButton.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { useMediaQuery } from "../../hooks/useWide.ts";
import { useNow } from "../../hooks/useNow.ts";
import { marksFor, type Mark } from "../../model/marks.ts";
import styles from "./Marks.module.css";

// Marks are the inbox marks a person makes on an agent: settle, snooze
// and pin, each undone by the same button. The list's next change shows the
// mark; until then the buttons wait.
export function Marks({ agent, address, fork, inbox }: { agent: Agent; address: string; fork: ReactNode; inbox: boolean }) {
  const id = useId();
  const compact = useMediaQuery("(width < 50rem), (height < 32rem)");
  const store = useDaemonStore();
  const run = useRunEffect();
  const now = useNow();
  const [pending, setPending] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const marks = marksFor(agent, address, now);

  if (!marks.length && !fork) {
    return null;
  }

  function make(mark: Mark) {
    setPending(mark.kind);
    setProblem(undefined);
    run(store.call(Method.mark, mark.params, markResultSchema).pipe(
      Effect.catch(({ message }) => Effect.sync(() => setProblem(`Could not ${mark.label.toLowerCase()}: ${message}`))),
      Effect.ensuring(Effect.sync(() => setPending(undefined))),
      Effect.asVoid,
    ));
  }

  const settleHelp = "Settle hides this agent from Inbox until its state changes. It keeps running. Show snoozed or settled agents and choose Unsettle to bring it back.";

  const action = (mark: Mark) => (
    <button key={mark.kind} type="button" title={mark.kind === "settle" ? settleHelp : undefined} aria-describedby={mark.kind === "settle" ? `${id}-settle` : undefined} disabled={pending !== undefined} aria-busy={pending === mark.kind} onClick={() => void make(mark)}>
      {mark.label}
    </button>
  );

  const menu = inbox ? compact : !compact;

  const actions = <>
    {marks.map(action)}
    {fork}
    {marks.length ? <p id={`${id}-settle`} className={compact ? styles.help : "visually-hidden"}>{settleHelp}</p> : null}
    {compact ? <HelpButton /> : null}
  </>;

  return (
    <div className={styles.marks} role="group" aria-label="Agent actions">
      {menu ? <>
        <button type="button" popoverTarget={id} aria-label={inbox ? "More agent actions" : "Agent actions"}>
          {inbox ? "More" : "Agent"}
        </button>
        <div className={styles.menu} id={id} popover="auto">{actions}</div>
      </> : actions}
      {problem ? <p className={styles.problem} role="alert">{problem}</p> : null}
    </div>
  );
}
