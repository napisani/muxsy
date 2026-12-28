import { createContext, use, useCallback } from "react";
import type { Send } from "../../api/contracts.ts";
import type { Delivery } from "../../model/delivery-state.ts";
import type { MessageQueue, SentFrom } from "../../model/messageQueue.ts";
import type { useAnswers } from "../AgentPanel/useAnswer.ts";
import type { Anchor, Annotation } from "./annotation.ts";

export type Draft = {
  text: string;
  annotations: readonly Annotation[];
  delivery: Delivery;
  from?: SentFrom;
};

export const emptyDraft: Draft = {
  text: "",
  annotations: [],
  delivery: { state: "idle" },
};

export type Jump = { address: string; anchor: Anchor };

type Edit = { anchor: Anchor; body: string; id?: number };

export type Drafts = {
  answers: ReturnType<typeof useAnswers>;
  drafts: ReadonlyMap<string, Draft>;
  jump?: Jump;
  setJump: (jump: Jump | undefined) => void;
  editText: (address: string, text: string) => void;
  save: (address: string, edit: Edit) => void;
  remove: (address: string, id: number) => void;
  /** Queues the draft. */
  send: (address: string) => void;
  /** Queues text without touching the draft; done gets the problem or the accepted send. */
  post: (
    address: string,
    text: string,
    from?: SentFrom,
    done?: (problem?: string, send?: Send) => void,
  ) => void;
  queue: MessageQueue;
  unsend: (address: string, id: string) => void;
  /** Takes a queued message back into the draft. */
  reopen: (address: string, send: Send) => void;
};

export const DraftContext = createContext<Drafts | null>(null);

export function useAnnotationDrafts() {
  const context = use(DraftContext);

  if (!context) {
    throw new Error("The annotation draft needs AnnotationDrafts.");
  }

  return context;
}

export function useAnnotationDraft(address: string) {
  const context = useAnnotationDrafts();
  const { setJump } = context;
  const clearJump = useCallback(() => setJump(undefined), [setJump]);

  return {
    answers: context.answers,
    ...(context.drafts.get(address) ?? emptyDraft),
    jump:
      context.jump?.address === address &&
      context.jump.anchor.href === location.hash
        ? context.jump.anchor
        : undefined,
    clearJump,
    jumpTo: (anchor: Anchor) => setJump({ address, anchor }),
    editText: (text: string) => context.editText(address, text),
    save: (edit: Edit) => context.save(address, edit),
    remove: (id: number) => context.remove(address, id),
    send: () => context.send(address),
  };
}
