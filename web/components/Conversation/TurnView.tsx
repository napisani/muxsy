import { memo, useState, type ReactNode } from "react";
import type { Turn } from "../../api/contracts.ts";
import { useNow } from "../../hooks/useNow.ts";
import { saidAt, workDone } from "../../model/conversation.ts";
import { senderName } from "../../model/queue.ts";
import type { HostParts } from "../../extensions/contracts.ts";
import { HostPart, AnswerActions, CardMount } from "../../extensions/Mount.tsx";
import { CopyReply } from "../AgentPanel/CopyReply.tsx";
import { Passage } from "../Passage/Passage.tsx";
import styles from "./Conversation.module.css";

function TurnHeader({ sender, time }: HostParts["muxsy.conversation/header"]) {
  return (
    <p className={styles.meta}>{[sender, time].filter(Boolean).join(" · ")}</p>
  );
}

// A longer prompt is folded: it is often a pasted log or a skill.
const LONG = 900;
const TALL = 10;

// How many steps of a turn under way show at once, so its prompt stays near.
const LATEST = 8;

function shortened(text: string): string {
  return text.split("\n", TALL).join("\n").slice(0, LONG).trimEnd();
}

type Step = NonNullable<Turn["steps"]>[number];

/** One prompt, the work it took, and the answer. */
export const TurnView = memo(function TurnView({
  turn,
  address,
  documents,
}: {
  documents?: ReadonlyMap<number, ReactNode>;
  turn: Turn;
  address: string;
}) {
  const now = useNow();
  const sender = senderName(turn);

  return (
    <article className={styles.turn} data-turn={turn.id}>
      <div className={styles.prompt}>
        <Prompt text={turn.prompt} />
        <HostPart
          name="muxsy.conversation/header"
          original={TurnHeader}
          model={{ sender, time: saidAt(turn.began, now), turn, address }}
        />
      </div>
      {turn.running ? <Working turn={turn} documents={documents} /> : null}
      {!turn.running && turn.step_count ? (
        <Steps turn={turn} now={now} documents={documents} />
      ) : null}
      {turn.answer ? (
        <>
          <Passage id={turn.id} text={turn.answer} />
          {turn.running ? null : (
            <>
              <CopyReply key={turn.answer} text={turn.answer}>
                <time dateTime={turn.ended}>{saidAt(turn.ended, now)}</time>
              </CopyReply>
              <AnswerActions turn={turn} address={address} />
            </>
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

/** The steps of a turn under way, counted by the second. */
function Working(props: Omit<StepsProps, "now">) {
  return <Steps {...props} now={useNow("seconds")} />;
}

type StepsProps = {
  turn: Turn;
  now: number;
  /** What to draw in place of a step, by its place in the turn's steps. */
  documents?: ReadonlyMap<number, ReactNode>;
};

/** Folded, except while the agent is at work and has said nothing since its last step, or to show a document. */
function Steps({ turn, now, documents }: StepsProps) {
  const { steps = [], step_count: count = 0 } = turn;
  const said = workDone(turn, now);
  const live = turn.running === true && !turn.answer;
  const [whole, setWhole] = useState(false);

  // A document is never among the steps left out.
  const from = Math.min(
    Math.max(0, steps.length - LATEST),
    ...(documents?.keys() ?? []),
  );

  const shown = live && !whole ? steps.slice(from) : steps;
  const earlier = steps.length - shown.length;

  if (steps.length === 0) {
    return <p className={styles.work}>{said}</p>;
  }

  return (
    <details className={styles.steps} open={live || Boolean(documents?.size)}>
      <summary>{said}</summary>
      {earlier > 0 ? (
        <button
          type="button"
          className={styles.earlier}
          onClick={() => setWhole(true)}
        >
          Show {earlier} earlier {earlier === 1 ? "step" : "steps"}
        </button>
      ) : null}
      <ol>
        {count > steps.length && !earlier ? (
          <li>{count - steps.length} earlier steps are not shown.</li>
        ) : null}
        {shown.map((step, index) => (
          // A step's place in its turn never changes.
          <li
            key={count - shown.length + index}
            data-said={!step.tool}
            aria-current={
              live && index === shown.length - 1 ? "step" : undefined
            }
          >
            {documents?.get(earlier + index) ?? <StepLine step={step} />}
          </li>
        ))}
      </ol>
    </details>
  );
}

function StepLine({ step }: { step: Step }) {
  const { tool, text = "", input, output } = step;

  const line = (
    <>
      {tool ? <b>{tool}</b> : null}
      <span>{text}</span>
    </>
  );

  return tool ? (
    <CardMount
      tool={tool}
      text={text}
      call={step.call}
      input={input}
      output={output}
      fallback={line}
    />
  ) : (
    line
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
