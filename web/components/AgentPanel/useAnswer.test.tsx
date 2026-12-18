import { Effect, Schema } from "effect";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { RpcError } from "../../api/contracts.ts";
import { DaemonStore } from "../../api/daemonStore.ts";
import { MalformedReply, type JsonValue } from "../../api/rpc.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { useAnswers } from "./useAnswer.ts";

type Answer = JsonValue | RpcError;

function answering(answers: Answer[]) {
  const store = new DaemonStore();
  const calls: [string, JsonValue][] = [];
  vi.spyOn(store, "call").mockImplementation((method, params, schema) => Effect.gen(function*() {
    calls.push([method, params]);
    const answer = answers.shift() ?? null;

    if (answer instanceof RpcError) {
      return yield* answer;
    }

    return yield* Schema.decodeUnknownEffect(schema)(answer).pipe(Effect.mapError(() => new MalformedReply({ message: "Invalid test response" })));
  }));
  const wrapper = ({ children }: { children: ReactNode }) => <DaemonContext value={store}>{children}</DaemonContext>;
  const { result } = renderHook(useAnswers, { wrapper });

  async function submit(text: string) {
    await act(async () => {
      result.current.edit("run", "q", text);
      result.current.submit("run", "a1", "q", "h1");
    });
  }

  return { result, calls, submit };
}

const screen = (state: string) => ({ agent: "a1", screen: "", screen_hash: "h2", changed: true, state });

describe("useAnswer", () => {
  it("types an answer into the screen that was seen, then Enter while it still waits", async () => {
    const { result, calls, submit } = answering([screen("awaiting_input"), screen("working")]);
    await submit("feat/hermes\nplease");
    expect(calls).toEqual([
      ["agent.input", { agent: "a1", screen_hash: "h1", text: "feat/hermes please" }],
      ["agent.input", { agent: "a1", screen_hash: "h2", keys: ["Enter"] }],
    ]);
    expect(result.current.drafts.get("run")).toMatchObject({ state: "done", text: "", note: "Answer input confirmed." });
  });

  it("presses no Enter once the typed text answered by itself", async () => {
    const { calls, submit } = answering([screen("working")]);
    await submit("1");
    expect(calls).toHaveLength(1);
  });

  it.each([1019, 1020])("retains refused input (%i) without sending a message", async (code) => {
    const { result, calls, submit } = answering([new RpcError({ code, message: "changed" })]);
    await submit("yes");
    expect(calls.map(([method]) => method)).toEqual(["agent.input"]);
    expect(result.current.drafts.get("run")).toMatchObject({ state: "failed", text: "yes" });
  });

  it("never replays text when Enter fails after typing", async () => {
    const { result, calls, submit } = answering([screen("awaiting_input"), new RpcError({ code: 1019, message: "not waiting" })]);
    await submit("ok");
    expect(result.current.drafts.get("run")?.note).toContain("Text entered. Enter refused");
    await act(async () => result.current.submit("run", "a1", "q", "h1"));
    expect(calls.map(([method]) => method)).toEqual(["agent.input", "agent.input"]);
  });

  it("isolates questions and keeps an uncertain outcome for review", async () => {
    const { result, calls, submit } = answering([]);
    act(() => {
      result.current.edit("run", "q", "draft");
      result.current.submit("run", "a1", "other", "h2");
      result.current.submit("other", "a2", "q", "h1");
    });
    expect(calls).toHaveLength(0);
    await submit("draft");
    expect(result.current.drafts.get("run")).toMatchObject({ state: "failed", text: "draft", note: expect.stringContaining("unconfirmed") });
  });
});
