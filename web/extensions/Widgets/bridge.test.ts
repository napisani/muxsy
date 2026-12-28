import { expect, it, vi } from "bun:test";
import type { JsonValue } from "../../api/rpc.ts";
import { connectFrame } from "./bridge.ts";

it("queues only bounded messages from the live, initialized document, and says whether each went", async () => {
  const queued = vi.fn((_text: string, done: (success: boolean) => void) =>
    done(true),
  );

  const write = vi.fn();
  const report = vi.fn();
  const answer = vi.fn();
  const { port1, port2: port } = new MessageChannel();

  const bridge = connectFrame(
    port1,
    {
      id: "example",
      revision: 3,
      run: "",
      pane: "%1",
      title: "Poll",
      html: "<p>Poll</p>",
      version: 2,
      state: {},
      data: {},
    },
    { write, send: queued, report },
  );

  const post = (method: string, params?: JsonValue, id?: number) =>
    port.postMessage(JSON.stringify({ jsonrpc: "2.0", id, method, params }));

  const message = (text: string, id = 1) =>
    post("ui/message", { role: "user", content: [{ type: "text", text }] }, id);

  port.onmessage = ({ data }) => answer(data);
  message("too early");
  post(
    "ui/initialize",
    {
      protocolVersion: "2026-01-26",
      appCapabilities: {},
      appInfo: { name: "test", version: "1" },
    },
    0,
  );
  post("ui/notifications/initialized");
  post("agent.send", { agent: "a2" }, 2);
  post("muxsy/state", { expected: 1, value: {} }, 3);
  port.postMessage("not JSON");
  message("x".repeat(30_000));
  message(" ", 4);
  message("live", 5);
  post("muxsy/error", { error: "boom" });
  await vi.waitFor(() => expect(report).toHaveBeenCalledWith("boom"));
  expect(queued.mock.calls.map(([text]) => text)).toEqual(["live"]);
  await vi.waitFor(() =>
    expect(answer).toHaveBeenCalledWith({ jsonrpc: "2.0", id: 5, result: {} }),
  );
  expect(answer).toHaveBeenCalledWith(
    expect.objectContaining({ id: 4, error: expect.anything() }),
  );
  expect(write).not.toHaveBeenCalled();

  bridge.close();
  message("closed");
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(queued).toHaveBeenCalledOnce();
  port.close();
});
