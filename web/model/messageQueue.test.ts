import { Effect } from "effect";
import { expect, it, vi } from "bun:test";
import { DaemonStore } from "../api/daemonStore.ts";
import { ErrorCode, RpcError } from "../api/contracts.ts";
import { createMessageQueue } from "./messageQueue.ts";

it("keeps showing what waits through a failed read, until the daemon knows of none", async () => {
  const store = new DaemonStore();
  const queue = createMessageQueue(store);

  const waiting = {
    id: "m1",
    agent: "a1",
    state: "held",
    message: "Still here",
  };

  const call = vi
    .spyOn(store, "call")
    .mockReturnValue(Effect.succeed({ sends: [waiting] }));

  await Effect.runPromise(queue.read("a1"));
  call.mockReturnValue(
    Effect.fail(
      new RpcError({ code: ErrorCode.disabled, message: "try later" }),
    ),
  );
  await Effect.runPromise(queue.read("a1"));
  expect(queue.state.value.get("a1")).toEqual([waiting]);
  call.mockReturnValue(
    Effect.fail(
      new RpcError({ code: ErrorCode.invalidParams, message: "no agent" }),
    ),
  );
  await Effect.runPromise(queue.read("a1"));
  expect(queue.state.value.get("a1")).toEqual([]);
});
