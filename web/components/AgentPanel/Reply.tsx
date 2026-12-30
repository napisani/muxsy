import {
  ComposerControls,
  ComposerSuggestions,
} from "../../extensions/Mount.tsx";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import type { Agent } from "../../api/contracts.ts";
import { deliveryBusy } from "../../model/delivery-state.ts";
import { AgentState } from "../../model/present.ts";
import { useAnnotationDraft } from "../Annotations/draftContext.ts";
import { PromptInput } from "../PromptInput/PromptInput.tsx";
import styles from "./AgentPanel.module.css";

type ReplyProps = {
  address: string;
  agent: Agent;
  waiting: boolean;
  hash?: string;
  waitingPane?: string;
};

function useAnswerBox(
  { address, agent, waiting, hash = "", waitingPane = "" }: ReplyProps,
  draft: ReturnType<typeof useAnnotationDraft>,
) {
  const { answers } = draft;
  const key = JSON.stringify([address, agent.session, agent.pane, agent.pid]);
  const question = JSON.stringify([agent.since, agent.state, hash]);
  const answer = answers.drafts.get(key);
  const text = answer?.text ?? "";
  const state = answer?.state;
  const sending = state === "sending";

  const review =
    Boolean(text) &&
    !sending &&
    (!waiting || state === "failed" || (hash && answer?.question !== question));

  const note =
    answer?.note ??
    (review ? "Question changed. Review your previous answer." : undefined);

  const edit = (value: string) => answers.edit(key, question, value);

  return {
    text,
    review,
    note,
    edit,
    failed: state === "failed",
    readOnly: sending,
    ready: !sending && hash && !review && text.trim(),
    reuse: () => answers.edit(key, question, text, true),
    submit: () => answers.submit(key, address, question, hash, waitingPane),
    /** Set while the answer is in the question's own field and waits only for Enter. */
    enter:
      waiting && awaitsEnter(answer, hash)
        ? () => answers.enter(key, address, hash)
        : undefined,
    editMessage: (value: string) => {
      if (state === "done") {
        edit("");
      }

      draft.editText(value);
    },
  };
}

function awaitsEnter(
  answer: { enterHash?: string } | undefined,
  hash?: string,
) {
  return Boolean(hash) && answer?.enterHash === hash;
}

function AnswerReview({
  box,
  waiting,
  hash,
}: {
  box: ReturnType<typeof useAnswerBox>;
  waiting: boolean;
  hash?: string;
}) {
  if (box.enter || !box.review) {
    return null;
  }

  return (
    <div className={styles.review}>
      {waiting ? (
        <button type="button" disabled={!hash} onClick={box.reuse}>
          Reuse answer
        </button>
      ) : (
        <details>
          <summary>Previous answer</summary>
          <p>{box.text}</p>
        </details>
      )}
      <button type="button" onClick={() => box.edit("")}>
        Discard answer
      </button>
    </div>
  );
}

function sendLabel(agent: Agent, waiting: boolean) {
  if (waiting) {
    return "Answer";
  }

  return agent.state === AgentState.working ? "Queue" : "Send";
}

function SubmitButtons({
  label,
  ready,
  enter,
}: {
  label: string;
  ready: boolean;
  enter?: () => void;
}) {
  return (
    <div className={styles.submit}>
      {enter ? (
        <button type="button" className={styles.enter} onClick={enter}>
          Press Enter
        </button>
      ) : null}
      <button type="submit" className={styles.send} disabled={!ready}>
        {label}
      </button>
    </div>
  );
}

function useMessageControls(
  address: string,
  text: string,
  edit: (value: string) => void,
  waiting: boolean,
  readOnly: boolean,
) {
  const input = useRef<HTMLTextAreaElement>(null);
  const restore = useRef<number>(undefined);

  const [range, select] = useState<{
    address: string;
    value: string;
    start: number;
    end: number;
  }>();

  function read(field: HTMLTextAreaElement) {
    select({
      address,
      value: field.value,
      start: field.selectionStart,
      end: field.selectionEnd,
    });
  }

  const { start, end } =
    range?.address === address && range.value === text
      ? range
      : { start: text.length, end: text.length };

  useLayoutEffect(() => {
    const at = restore.current;

    if (at !== undefined && input.current) {
      restore.current = undefined;
      input.current.focus({ preventScroll: true });
      input.current.setSelectionRange(at, at);
    }
  });

  function replace(from: number, to: number, withText: string) {
    if (
      !input.current ||
      input.current.readOnly ||
      input.current.value !== text
    ) {
      return;
    }

    const next = text.slice(0, from) + withText + text.slice(to);
    const at = from + withText.length;
    restore.current = at;
    select({ address, value: next, start: at, end: at });
    edit(next);
  }

  return {
    input: useCallback((node: HTMLTextAreaElement | null) => {
      input.current = node;
    }, []),
    read,
    composer:
      waiting || readOnly
        ? undefined
        : {
            address,
            text,
            selection: { start, end, text: text.slice(start, end) },
            insert: (more: string) => replace(end, end, more),
            replaceSelection: (more: string) => replace(start, end, more),
            attach: (title: string, body: string) =>
              replace(
                text.length,
                text.length,
                (text ? "\n\n" : "") + title + ":\n" + body,
              ),
          },
  };
}

export function Reply(props: ReplyProps) {
  const { address, agent, waiting, hash } = props;
  const draft = useAnnotationDraft(address);
  const box = useAnswerBox(props, draft);
  const text = waiting ? box.text : draft.text;
  const readOnly = waiting ? box.readOnly : deliveryBusy(draft.delivery);

  const ready = waiting
    ? box.ready
    : !readOnly && (text.trim() || draft.annotations.length > 0);

  const id = `reply-${address}`;

  const { composer, input, read } = useMessageControls(
    address,
    text,
    box.editMessage,
    waiting,
    readOnly,
  );

  const annotations = draft.annotations.length
    ? "Answers are sent without annotations. Annotations stay in your next-message draft."
    : undefined;

  const problem =
    draft.delivery.state === "failed" ? draft.delivery.problem : undefined;

  const status = [box.note, waiting ? annotations : problem]
    .filter(Boolean)
    .join(" ");

  const failed = box.failed || (!waiting && problem);

  return (
    <form
      className={styles.reply}
      onSubmit={(event) => {
        event.preventDefault();

        // With nothing typed, Enter is the one the question still waits for.
        if (waiting && box.enter && !text.trim()) {
          box.enter();

          return;
        }

        if (ready) {
          event.currentTarget
            .querySelector("textarea")
            ?.focus({ preventScroll: true });

          if (waiting) {
            box.submit();
          } else {
            draft.send();
          }
        }
      }}
    >
      <AnswerReview box={box} waiting={waiting} hash={hash} />
      <label className="visually-hidden" htmlFor={id}>
        {waiting ? `Answer ${agent.kind}` : `Message ${agent.kind}`}
      </label>
      <PromptInput
        inputRef={input}
        onRange={read}
        id={id}
        className={styles.input}
        rows={1}
        placeholder={waiting ? "Type your answer" : `Message ${agent.kind}`}
        describedBy={status ? `${id}-helper` : undefined}
        value={text}
        onChange={waiting ? box.edit : box.editMessage}
        readOnly={readOnly}
        target={composer ? { agent: address } : undefined}
        enterKeyHint="send"
      />
      {composer ? <ComposerSuggestions {...composer} /> : null}
      <div className={styles.replyBar}>
        <p
          id={`${id}-helper`}
          className={failed ? styles.problem : styles.helper}
          role="status"
          aria-atomic="true"
        >
          {status ? `${address}: ${status}` : null}
        </p>
        {composer ? <ComposerControls {...composer} /> : null}
        <SubmitButtons
          label={sendLabel(agent, waiting)}
          ready={Boolean(ready)}
          enter={box.enter}
        />
      </div>
    </form>
  );
}
