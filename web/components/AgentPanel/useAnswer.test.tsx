import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { RpcError } from "../../api/contracts.ts";
import { DaemonStore } from "../../api/daemonStore.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { useAnswer } from "./useAnswer.ts";

type Answer = JsonValue | RpcError;

function answering(answers: Answer[]) {
  const store = new DaemonStore();
  const calls: [string, JsonValue][] = [];
  vi.spyOn(store, "call").mockImplementation(async (method, params) => {
    calls.push([method, params]);
    const answer = answers.shift() ?? null;
    if (answer instanceof RpcError) {
      throw answer;
    }
    return JSON.parse(JSON.stringify(answer));
  });
  const wrapper = ({ children }: { children: ReactNode }) => <DaemonContext value={store}>{children}</DaemonContext>;
  const { result } = renderHook(() => useAnswer("a1", "h1"), { wrapper });
  return { result, calls };
}

const screen = (state: string) => ({ agent: "a1", screen: "", screen_hash: "h2", changed: true, state });

describe("useAnswer", () => {
  it("types an answer into the screen that was seen, then Enter while it still waits", async () => {
    const { result, calls } = answering([screen("awaiting_input"), screen("working")]);
    await act(() => result.current.submit("feat/hermes\nplease"));
    expect(calls).toEqual([
      ["agent.input", { agent: "a1", screen_hash: "h1", text: "feat/hermes please" }],
      ["agent.input", { agent: "a1", screen_hash: "h2", keys: ["Enter"] }],
    ]);
    expect(result.current.delivery).toEqual({ state: "done", note: "Answered." });
  });

  it("presses no Enter once the typed text answered by itself", async () => {
    const { result, calls } = answering([screen("working")]);
    await act(() => result.current.submit("1"));
    expect(calls).toHaveLength(1);
  });

  it("types nothing into a screen that changed since it was seen", async () => {
    const { result } = answering([new RpcError(1020, "changed")]);
    await act(() => result.current.submit("yes"));
    expect(result.current.delivery.state).toBe("failed");
  });

  it("sends the text as a message to an agent that stopped waiting", async () => {
    const { result, calls } = answering([new RpcError(1019, "not waiting"), { id: "s1", agent: "a1", state: "held" }]);
    await act(() => result.current.submit("thanks"));
    expect(calls.map(([method]) => method)).toEqual(["agent.input", "agent.send"]);
    expect(result.current.delivery).toEqual({ state: "done", note: "It takes your message once it can." });
  });
});
