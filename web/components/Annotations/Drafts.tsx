import { useRef, useState, type ReactNode } from "react";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { sendMessage } from "../../model/delivery.ts";
import { annotatedMessage } from "./annotation.ts";
import { DraftContext, emptyDraft, type Draft, type Drafts, type Jump } from "./draftContext.ts";

export function AnnotationDrafts({ children }: { children: ReactNode }) {
  const store = useDaemonStore();
  const [drafts, setDrafts] = useState<ReadonlyMap<string, Draft>>(() => new Map());
  const [jump, setJump] = useState<Jump>();
  const nextId = useRef(0);
  const sending = useRef(new Set<string>());

  function update(address: string, change: (draft: Draft) => Draft) {
    setDrafts((previous) => new Map(previous).set(address, change(previous.get(address) ?? emptyDraft)));
  }

  async function send(address: string) {
    const draft = drafts.get(address) ?? emptyDraft;
    const text = annotatedMessage(draft.text, draft.annotations);
    if (!text || sending.current.has(address)) {
      return;
    }
    sending.current.add(address);
    update(address, (current) => ({ ...current, delivery: { state: "sending" } }));
    try {
      const delivery = await sendMessage(store, address, text);
      update(address, (current) => ({ ...(delivery.state === "done" ? emptyDraft : current), delivery }));
    } catch (error) {
      const problem = error instanceof Error ? error.message : String(error);
      update(address, (current) => ({ ...current, delivery: { state: "failed", problem } }));
    } finally {
      sending.current.delete(address);
    }
  }

  function edit(address: string, change: (draft: Draft) => Draft) {
    if (!sending.current.has(address)) {
      update(address, change);
    }
  }

  const value: Drafts = {
    drafts, jump, setJump, send,
    editText: (address, text) => edit(address, (draft) => ({ ...draft, text, delivery: { state: "idle" } })),
    save: (address, { anchor, body, id }) => {
      const annotation = { anchor, body, id: id ?? ++nextId.current };
      edit(address, (draft) => ({
        ...draft,
        annotations: id === undefined ? [...draft.annotations, annotation] : draft.annotations.map((item) => item.id === id ? annotation : item),
      }));
    },
    remove: (address, id) => update(address, (draft) => ({ ...draft, annotations: draft.annotations.filter((item) => item.id !== id) })),
  };

  return <DraftContext value={value}>{children}</DraftContext>;
}
