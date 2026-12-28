import { useAtomRef } from "@effect/atom-react";
import { Effect } from "effect";
import { AtomRef } from "effect/reactivity";
import { useState } from "react";
import {
  ErrorCode,
  Method,
  RpcError,
  inputResultSchema,
} from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore, type WebDaemon } from "../../hooks/useDaemon.ts";
import { askingState } from "../../model/present.ts";
import { parseScreen, screenText, tidy } from "../../model/screen.ts";
import type { CallProblem } from "../../api/rpc.ts";

type Answer = {
  question: string;
  text: string;
  state: "editing" | "sending" | "failed" | "done";
  note?: string;
  enterHash?: string;
};

function failure(error: CallProblem, typed: boolean): string {
  const refused =
    error instanceof RpcError &&
    (error.code === ErrorCode.screenChanged ||
      error.code === ErrorCode.notWaiting ||
      error.code === ErrorCode.disabled ||
      error.code === ErrorCode.forbidden ||
      error.code === ErrorCode.invalidParams);

  if (typed) {
    return `Text entered. Enter ${refused ? "refused" : "unconfirmed"}. Check the terminal before trying again.`;
  }

  return refused
    ? `Answer refused: ${error.message}`
    : "Input unconfirmed. Check the terminal before trying again.";
}

function inserted(before: string, after: string, text: string) {
  if (!before || after.length !== before.length + text.length) {
    return false;
  }

  for (let start = 0; start <= before.length; start++) {
    if (after.startsWith(text, start) && after.endsWith(before.slice(start))) {
      return true;
    }

    if (before[start] !== after[start]) {
      break;
    }
  }

  return false;
}

function pressEnter(store: WebDaemon, address: string, hash: string) {
  return store
    .call(
      Method.input,
      { agent: address, screen_hash: hash, keys: ["Enter"] },
      inputResultSchema,
    )
    .pipe(
      Effect.mapError((error) => failure(error, true)),
      Effect.as(undefined),
    );
}

const answer = Effect.fnUntraced(function* (
  store: WebDaemon,
  address: string,
  hash: string,
  text: string,
  pane: string,
) {
  const typed = yield* store
    .call(
      Method.input,
      { agent: address, screen_hash: hash, text },
      inputResultSchema,
    )
    .pipe(Effect.mapError((error) => failure(error, false)));

  if (!askingState(typed.state)) {
    return undefined;
  }

  // A shortcut can advance to another question without leaving the waiting state.
  const after = screenText(tidy(parseScreen(typed.screen)));

  if (!typed.changed || !inserted(pane, after, text)) {
    return typed.screen_hash;
  }

  return yield* pressEnter(store, address, typed.screen_hash);
});

export function useAnswers() {
  const store = useDaemonStore();
  const run = useRunEffect();

  const [state] = useState(() =>
    AtomRef.make<ReadonlyMap<string, Answer>>(new Map()),
  );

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

  function submit(
    key: string,
    address: string,
    question: string,
    hash: string,
    pane: string,
  ) {
    const draft = state.value.get(key);

    if (
      !hash ||
      draft?.state !== "editing" ||
      draft.question !== question ||
      !draft.text.trim()
    ) {
      return;
    }

    const text = draft.text.replace(/\s*\n\s*/g, " ").trim();
    send(key, draft, answer(store, address, hash, text, pane));
  }

  function enter(key: string, address: string, hash: string) {
    const draft = state.value.get(key);

    if (hash && draft?.state === "done" && draft.enterHash === hash) {
      send(key, draft, pressEnter(store, address, hash));
    }
  }

  function send(
    key: string,
    draft: Answer,
    input: Effect.Effect<string | undefined, string>,
  ) {
    const { question, text } = draft;
    put(key, { question, text, state: "sending", note: "Sending answer…" });

    run(
      input.pipe(
        Effect.matchEffect({
          onSuccess: (enterHash) =>
            Effect.gen(function* () {
              const receipt: Answer = {
                question,
                text: "",
                state: "done",
                enterHash,
                note: enterHash
                  ? "Text sent without Enter."
                  : "Answer input confirmed.",
              };

              put(key, receipt);

              yield* Effect.sleep(8000);

              if (state.value.get(key) === receipt) {
                // The button stays available on this screen even after its receipt fades.
                put(
                  key,
                  enterHash ? { ...receipt, note: undefined } : undefined,
                );
              }
            }),
          onFailure: (note) =>
            Effect.sync(() =>
              put(key, { question, text, state: "failed", note }),
            ),
        }),
      ),
    );
  }

  return { drafts, edit, submit, enter };
}
