import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react";
import { ErrorCode, RpcError } from "../../api/contracts.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { checkSend, deliveryBusy, sendMessage, type Delivery } from "../../model/delivery.ts";
import { annotatedMessage } from "./annotation.ts";
import { DraftContext, emptyDraft, type Draft, type Drafts, type Jump } from "./draftContext.ts";

export function AnnotationDrafts({ children }: { children: ReactNode }) {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const [drafts, setDrafts] = useState<ReadonlyMap<string, Draft>>(() => new Map());
  const [jump, setJump] = useState<Jump>();
  const nextId = useRef(0);
  const sending = useRef(new Set<string>());

  function update(address: string, change: (draft: Draft) => Draft) {
    setDrafts((previous) => new Map(previous).set(address, change(previous.get(address) ?? emptyDraft)));
  }

  function receive(address: string, delivery: Delivery) {
    update(address, (draft) => ({ ...(delivery.state === "done" ? emptyDraft : draft), delivery }));
  }

  const pending = [...drafts].some(([, draft]) => draft.delivery.state === "pending");
  const poll = useEffectEvent(async (signal: AbortSignal) => {
    await Promise.all([...drafts].map(async ([address, draft]) => {
      if (draft.delivery.state !== "pending") {
        return;
      }
      const { id, note } = draft.delivery;
      try {
        const delivery = await checkSend(store, id);
        if (!signal.aborted && (delivery.state !== "pending" || delivery.note !== note)) {
          receive(address, delivery);
        }
      } catch (error) {
        if (!signal.aborted && error instanceof RpcError && error.code === ErrorCode.invalidParams) {
          receive(address, { state: "failed", problem: `Cannot find send ${id}. Check the agent before sending again.` });
        }
      }
    }));
  });

  useEffect(() => {
    if (!online || !pending) {
      return;
    }
    const stop = new AbortController();
    let timer: number | undefined;
    async function refresh() {
      await poll(stop.signal);
      if (!stop.signal.aborted) {
        timer = window.setTimeout(refresh, 1250);
      }
    }
    void refresh();
    return () => { stop.abort(); window.clearTimeout(timer); };
  }, [online, pending]);

  async function send(address: string) {
    const draft = drafts.get(address) ?? emptyDraft;
    const text = annotatedMessage(draft.text, draft.annotations);
    if (!text || sending.current.has(address) || deliveryBusy(draft.delivery)) {
      return;
    }
    sending.current.add(address);
    update(address, (current) => ({ ...current, delivery: { state: "sending" } }));
    try {
      receive(address, await sendMessage(store, address, text));
    } catch (error) {
      const detail = error instanceof Error ? `: ${error.message}` : "";
      receive(address, { state: "failed", problem: `Could not confirm the send${detail}. Check the agent before sending again.` });
    } finally {
      sending.current.delete(address);
    }
  }

  function edit(address: string, change: (draft: Draft) => Draft) {
    if (!sending.current.has(address)) {
      update(address, (draft) => deliveryBusy(draft.delivery) ? draft : change(draft));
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
    remove: (address, id) => edit(address, (draft) => ({ ...draft, annotations: draft.annotations.filter((item) => item.id !== id) })),
  };

  return <DraftContext value={value}>{children}</DraftContext>;
}
