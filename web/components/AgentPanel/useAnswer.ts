import { useState } from "react";
import { ErrorCode, Method, RpcError, inputResultSchema } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { sendMessage, type Delivery } from "../../model/delivery.ts";
import { askingState } from "../../model/present.ts";

/** Types an answer into the screen named by hash, or sends it if the agent stopped waiting. */
export function useAnswer(address: string, hash: string | undefined) {
  const store = useDaemonStore();
  const [delivery, setDelivery] = useState<Delivery>({ state: "idle" });

  async function answer(text: string): Promise<Delivery> {
    if (!hash) {
      return { state: "failed", problem: "Its screen is still loading; try again in a moment." };
    }
    try {
      const typed = await store.call(Method.input, { agent: address, screen_hash: hash, text }, inputResultSchema);
      // Typing a menu's number can answer it by itself, so Enter goes only to
      // an agent still waiting.
      if (askingState(typed.state)) {
        await store.call(Method.input, { agent: address, screen_hash: typed.screen_hash, keys: ["Enter"] }, inputResultSchema);
      }
      return { state: "done", note: "Answered." };
    } catch (error) {
      if (error instanceof RpcError && error.code === ErrorCode.screenChanged) {
        return { state: "failed", problem: "Its screen changed before your answer went in. Read it again, then answer." };
      }
      if (error instanceof RpcError && error.code === ErrorCode.notWaiting) {
        const sent = await sendMessage(store, address, text);
        return sent.state === "pending" ? { state: "done", note: "It takes your message once it can." } : sent;
      }
      throw error;
    }
  }

  async function submit(raw: string): Promise<boolean> {
    // An answer is typed on one line, as the picker types a paste.
    const text = raw.replace(/\s*\n\s*/g, " ").trim();
    if (!text) {
      return false;
    }
    setDelivery({ state: "sending" });
    try {
      const result = await answer(text);
      setDelivery(result);
      return result.state === "done";
    } catch (error) {
      setDelivery({ state: "failed", problem: error instanceof Error ? error.message : String(error) });
      return false;
    }
  }

  return { delivery, submit };
}
