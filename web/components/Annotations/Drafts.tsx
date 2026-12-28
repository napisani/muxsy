import { useAtomRef } from "@effect/atom-react";
import { Effect } from "effect";
import { AtomRef } from "effect/reactivity";
import { useEffect, useRef, useState, type ReactNode } from "react";
import type { Send } from "../../api/contracts.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { beginDelivery, deliveryBusy } from "../../model/delivery-state.ts";
import { createMessageQueue, type SentFrom } from "../../model/messageQueue.ts";
import { useAnswers } from "../AgentPanel/useAnswer.ts";
import { annotatedMessage } from "./annotation.ts";
import {
  DraftContext,
  emptyDraft,
  type Draft,
  type Drafts,
  type Jump,
} from "./draftContext.ts";

/** One draft of two: first above second, sent from wherever first was. */
function joined(first: Draft, second: Draft): Omit<Draft, "delivery"> {
  return {
    text: [first.text, second.text].filter(Boolean).join("\n"),
    annotations: [...first.annotations, ...second.annotations],
    from: first.from ?? second.from,
  };
}

export function AnnotationDrafts({ children }: { children: ReactNode }) {
  const store = useDaemonStore();
  const [queue] = useState(() => createMessageQueue(store));

  const [state] = useState(() =>
    AtomRef.make<ReadonlyMap<string, Draft>>(new Map()),
  );

  const drafts = useAtomRef(state);
  const [jump, setJump] = useState<Jump>();
  const nextId = useRef(0);
  /** Drafts still queued, by send, so taking one back returns its annotations too. */
  const sent = useRef(new Map<string, Draft>());
  const reopening = useRef(new Set<string>());
  const run = useRunEffect();
  const { connection } = useDaemon();
  const online = connection.state === "live";

  useEffect(
    () => (online ? mountEffect(queue.poll) : undefined),
    [online, queue],
  );

  function update(address: string, change: (draft: Draft) => Draft) {
    state.update((previous) =>
      new Map(previous).set(
        address,
        change(previous.get(address) ?? emptyDraft),
      ),
    );
  }

  function send(address: string) {
    run(
      Effect.gen(function* () {
        const draft = state.value.get(address) ?? emptyDraft;
        const text = annotatedMessage(draft.text, draft.annotations);

        const delivery = beginDelivery(text, draft.delivery);

        if (!delivery) {
          return;
        }

        // The box empties at once, so what returns to it meanwhile is not lost with what was sent.
        update(address, () => ({ ...emptyDraft, delivery }));
        yield* queue.enqueue(address, text, draft.from).pipe(
          Effect.match({
            onSuccess: ({ id }) => {
              sent.current = new Map(
                [...sent.current].filter(([other]) => queue.holds(other)),
              ).set(id, draft);
              update(address, (current) => ({
                ...current,
                delivery: { state: "idle" },
              }));
            },
            onFailure: ({ message }) =>
              update(address, (current) => ({
                ...joined(draft, current),
                delivery: {
                  state: "failed",
                  problem: `Could not confirm the send: ${message}. Check the agent before sending again.`,
                },
              })),
          }),
        );
      }),
    );
  }

  function post(
    address: string,
    text: string,
    from?: SentFrom,
    done?: (problem?: string, send?: Send) => void,
  ) {
    run(
      queue.enqueue(address, text, from).pipe(
        Effect.match({
          onSuccess: (send) => done?.(undefined, send),
          onFailure: ({ message }) => {
            if (done) {
              done(message);
            } else {
              update(address, (draft) => ({
                ...draft,
                delivery: { state: "failed", problem: `Not sent: ${message}` },
              }));
            }
          },
        }),
      ),
    );
  }

  function edit(address: string, change: (draft: Draft) => Draft) {
    update(address, (draft) =>
      deliveryBusy(draft.delivery) ? draft : change(draft),
    );
  }

  /** Puts a queued message back in the box, above anything typed since. */
  function reopen(address: string, { id, message = "", via, widget }: Send) {
    if (reopening.current.has(id)) {
      return;
    }

    reopening.current.add(id);

    const taken = sent.current.get(id) ?? {
      ...emptyDraft,
      text: message,
      from: widget ? { widget } : { via },
    };

    run(
      queue.remove(address, id).pipe(
        Effect.match({
          onSuccess: () =>
            update(address, (draft) => ({
              ...joined(taken, draft),
              delivery: deliveryBusy(draft.delivery)
                ? draft.delivery
                : { state: "idle" },
            })),
          onFailure: () => {},
        }),
        Effect.ensuring(Effect.sync(() => reopening.current.delete(id))),
      ),
    );
  }

  const value: Drafts = {
    drafts,
    jump,
    setJump,
    send,
    post,
    reopen,
    queue,
    answers: useAnswers(),
    unsend: (address, id) => run(queue.remove(address, id).pipe(Effect.ignore)),
    editText: (address, text) =>
      edit(address, (draft) => ({
        ...draft,
        text,
        from: text ? draft.from : undefined,
        delivery: { state: "idle" },
      })),
    save: (address, { anchor, body, id }) => {
      const annotation = { anchor, body, id: id ?? ++nextId.current };

      edit(address, (draft) => ({
        ...draft,
        annotations:
          id === undefined
            ? [...draft.annotations, annotation]
            : draft.annotations.map((item) =>
                item.id === id ? annotation : item,
              ),
      }));
    },
    remove: (address, id) =>
      edit(address, (draft) => ({
        ...draft,
        annotations: draft.annotations.filter((item) => item.id !== id),
      })),
  };

  return <DraftContext value={value}>{children}</DraftContext>;
}
