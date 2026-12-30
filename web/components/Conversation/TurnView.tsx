import { memo, useState } from "react";
import type { Turn } from "../../api/contracts.ts";
import { useNow } from "../../hooks/useNow.ts";
import { saidAt, workDone } from "../../model/conversation.ts";
import { senderName } from "../../model/queue.ts";
import { CopyReply } from "../AgentPanel/CopyReply.tsx";
import { Passage } from "../Passage/Passage.tsx";
import styles from "./Conversation.module.css";

// A longer prompt is folded: it is often a pasted log or a skill.
const LONG = 900;
const TALL = 10;

function shortened(text: string): string {
  return text.split("\n", TALL).join("\n").slice(0, LONG).trimEnd();
}

/** One prompt, the work it took, and the answer. */
export const TurnView = memo(function TurnView({ turn }: { turn: Turn }) {
  const now = useNow();
  const sender = senderName(turn);

  return (
    <article className={styles.turn} data-turn={turn.id}>
      <div className={styles.prompt}>
        <Prompt text={turn.prompt} />
        <p className={styles.meta}>
          {[sender, saidAt(turn.began, now)].filter(Boolean).join(" · ")}
        </p>
      </div>
      {turn.running ? <Working turn={turn} /> : null}
      {!turn.running && turn.step_count ? (
        <Steps turn={turn} now={now} />
      ) : null}
      {turn.answer ? (
        <>
          <Passage id={turn.id} text={turn.answer} />
          {turn.running ? null : (
            <CopyReply key={turn.answer} text={turn.answer}>
              <time dateTime={turn.ended}>{saidAt(turn.ended, now)}</time>
            </CopyReply>
          )}
        </>
      ) : null}
      <Ending turn={turn} />
    </article>
  );
});

function Prompt({ text }: { text: string }) {
  const [whole, setWhole] = useState(false);
  const short = shortened(text);
  const long = short.length < text.length;

  return (
    <div className={styles.bubble}>
      <p>{long && !whole ? `${short}…` : text}</p>
      {long ? (
        <button
          type="button"
          aria-expanded={whole}
          onClick={() => setWhole(!whole)}
        >
          {whole ? "Show less" : "Show all"}
        </button>
      ) : null}
    </div>
  );
}

/** The steps of a turn under way, counted by the second, and the one it is on. */
function Working({ turn }: { turn: Turn }) {
  const now = useNow("seconds");
  const step = turn.steps?.at(-1);

  return (
    <>
      <Steps turn={turn} now={now} />
      {step?.tool ? (
        <p className={styles.current}>
          <b>{step.tool}</b> {step.text}
        </p>
      ) : null}
    </>
  );
}

function Steps({ turn, now }: { turn: Turn; now: number }) {
  const { steps = [], step_count: count = 0 } = turn;
  const said = workDone(turn, now);

  if (steps.length === 0) {
    return <p className={styles.work}>{said}</p>;
  }

  return (
    <details className={styles.steps}>
      <summary>{said}</summary>
      <ol>
        {count > steps.length ? (
          <li>{count - steps.length} earlier steps are not shown.</li>
        ) : null}
        {steps.map((step, index) => (
          // A step's place in its turn never changes.
          <li key={count - steps.length + index} data-said={!step.tool}>
            {step.tool ? <b>{step.tool}</b> : null}
            <span title={step.text}>{step.text}</span>
          </li>
        ))}
      </ol>
    </details>
  );
}

function Ending({ turn }: { turn: Turn }) {
  const notes = [
    turn.outcome === "aborted" ? "Stopped before it finished." : "",
    turn.outcome === "errored" ? "This turn failed." : "",
    turn.cut ? "Part of this is too long to show here." : "",
  ].filter(Boolean);

  return notes.length > 0 ? (
    <p className={styles.note}>{notes.join(" ")}</p>
  ) : null;
}
