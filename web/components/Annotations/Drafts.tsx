import { useAtomRef } from "@effect/atom-react";
import { Effect, Schedule } from "effect";
import { AtomRef } from "effect/reactivity";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { ErrorCode, RpcError } from "../../api/contracts.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { beginDelivery, checkSend, deliveryBusy, sendMessage, type Delivery, pollableDelivery } from "../../model/delivery.ts";
import { useAnswers } from "../AgentPanel/useAnswer.ts";
import { annotatedMessage } from "./annotation.ts";
import { DraftContext, emptyDraft, type Draft, type Drafts, type Jump } from "./draftContext.ts";

export function AnnotationDrafts({ children }: { children: ReactNode }) {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const [state] = useState(() => AtomRef.make<ReadonlyMap<string, Draft>>(new Map()));
  const drafts = useAtomRef(state);
  const [jump, setJump] = useState<Jump>();
  const nextId = useRef(0);
  const run = useRunEffect();
  const pending = [...drafts.values()].some((draft) => pollableDelivery(draft.delivery) !== undefined);

  useEffect(() => {
    if (!online || !pending) {
      return;
    }

    const poll = Effect.suspend(() => Effect.forEach(state.value, ([address, draft]) => {
      const ready = pollableDelivery(draft.delivery);

      if (!ready) {
        return Effect.void;
      }

      const { id, note } = ready;

      const receive = (delivery: Delivery) => state.update((all) => {
        const current = all.get(address);

        if (current?.delivery.state !== "pending" || current.delivery.id !== id) {
          return all;
        }

        return new Map(all).set(address, delivered(current, delivery));
      });

      return checkSend(store, id).pipe(Effect.match({
        onSuccess: (delivery) => {
          if (delivery.state !== "pending" || delivery.note !== note) {
            receive(delivery);
          }
        },
        onFailure: (error) => {
          if (error instanceof RpcError && error.code === ErrorCode.invalidParams) {
            receive({ state: "failed", problem: `Cannot find send ${id}. Check the agent before sending again.` });
          }
        },
      }));
    }, { concurrency: "unbounded", discard: true }));

    return mountEffect(poll.pipe(Effect.repeat(Schedule.spaced(1250)), Effect.asVoid));
  }, [online, pending, state, store]);

  function update(address: string, change: (draft: Draft) => Draft) {
    state.update((previous) => new Map(previous).set(address, change(previous.get(address) ?? emptyDraft)));
  }

  function send(address: string) {
    run(Effect.gen(function*() {
      const draft = state.value.get(address) ?? emptyDraft;
      const text = annotatedMessage(draft.text, draft.annotations);

      const delivery = beginDelivery(text, draft.delivery);

      if (!delivery) {
        return;
      }

      update(address, (current) => ({ ...current, delivery }));
      yield* sendMessage(store, address, text).pipe(Effect.match({
        onSuccess: (delivery) => update(address, (current) => delivered(current, delivery)),
        onFailure: ({ message }) => update(address, (current) => delivered(current, {
          state: "failed", problem: `Could not confirm the send: ${message}. Check the agent before sending again.`,
        })),
      }));
    }));
  }

  function edit(address: string, change: (draft: Draft) => Draft) {
    update(address, (draft) => deliveryBusy(draft.delivery) ? draft : change(draft));
  }

  const value: Drafts = {
    drafts, jump, setJump, send, answers: useAnswers(),
    editText: (address, text) => edit(address, (draft) => ({ ...draft, text, delivery: { state: "idle" } })),
    save: (address, { anchor, body, id }) => {
      const annotation = { anchor, body, id: id ?? ++nextId.current };

      edit(address, (draft) => ({
        ...draft,
        annotations: id === undefined ? [...draft.annotations, annotation] : draft.annotations.map((item) => item.id === id ? annotation : item),
      }));
    },
    remove: (address, id) => edit(address, (draft) => ({ ...draft, annotations: draft.annotations.filter((item) => item.id !== id) })),
  };

  return <DraftContext value={value}>{children}</DraftContext>;
}

function delivered(draft: Draft, delivery: Delivery): Draft {
  return { ...(delivery.state === "done" ? emptyDraft : draft), delivery };
}
