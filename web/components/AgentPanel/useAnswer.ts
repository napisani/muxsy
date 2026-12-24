import { useAtomRef } from "@effect/atom-react";
import { Effect } from "effect";
import { AtomRef } from "effect/reactivity";
import { useState } from "react";
import { ErrorCode, Method, RpcError, inputResultSchema } from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore, type WebDaemon } from "../../hooks/useDaemon.ts";
import { askingState } from "../../model/present.ts";
import type { CallProblem } from "../../api/rpc.ts";

type Answer = {
  question: string;
  text: string;
  state: "editing" | "sending" | "failed" | "done";
  note?: string;
};

function failure(error: CallProblem, typed: boolean): string {
  const refused = error instanceof RpcError && (
    error.code === ErrorCode.screenChanged || error.code === ErrorCode.notWaiting ||
    error.code === ErrorCode.disabled || error.code === ErrorCode.forbidden || error.code === ErrorCode.invalidParams
  );

  if (typed) {
    return `Text entered. Enter ${refused ? "refused" : "unconfirmed"}. Check the terminal before trying again.`;
  }

  return refused ? `Answer refused: ${error.message}` : "Input unconfirmed. Check the terminal before trying again.";
}

const answer = Effect.fnUntraced(function*(store: WebDaemon, address: string, hash: string, text: string) {
  const typed = yield* store.call(Method.input, { agent: address, screen_hash: hash, text }, inputResultSchema).pipe(
    Effect.mapError((error) => failure(error, false)),
  );

  // A menu choice can answer by itself. Never replay text if the second guard fails.
  if (askingState(typed.state)) {
    yield* store.call(Method.input, { agent: address, screen_hash: typed.screen_hash, keys: ["Enter"] }, inputResultSchema).pipe(
      Effect.mapError((error) => failure(error, true)),
    );
  }
});

export function useAnswers() {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [state] = useState(() => AtomRef.make<ReadonlyMap<string, Answer>>(new Map()));
  const drafts = useAtomRef(state);

  function put(key: string, value?: Answer) {
    state.update((all) => {
      const next = new Map(all);

      if (value) {
        next.set(key, value);
      } else {
        next.delete(key);
      }

      return next;
    });
  }

  function edit(key: string, question: string, text: string, reuse = false) {
    const draft = state.value.get(key);

    if (draft?.state === "sending") {
      return;
    }

    // Typing must not approve a changed screen or retry an uncertain delivery.
    if (text && draft?.text && !reuse) {
      put(key, { ...draft, text });

      return;
    }

    put(key, text ? { question, text, state: "editing" } : undefined);
  }

  function submit(key: string, address: string, question: string, hash: string) {
    const draft = state.value.get(key);

    if (!hash || draft?.state !== "editing" || draft.question !== question || !draft.text.trim()) {
      return;
    }

    put(key, { ...draft, state: "sending", note: "Sending answer…" });
    const receipt: Answer = { question, text: "", state: "done", note: "Answer input confirmed." };
    run(answer(store, address, hash, draft.text.replace(/\s*\n\s*/g, " ").trim()).pipe(Effect.matchEffect({
      onSuccess: () => Effect.gen(function*() {
        put(key, receipt);
        yield* Effect.sleep(8000);

        if (state.value.get(key) === receipt) {
          put(key);
        }
      }),
      onFailure: (note) => Effect.sync(() => put(key, { ...draft, state: "failed", note })),
    })));
  }

  return { drafts, edit, submit };
}
