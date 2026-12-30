import { expect, it, vi } from "bun:test";
import type { JsonValue } from "../../api/rpc.ts";
import { connectFrame, type MergeState } from "./bridge.ts";

it("queues only bounded messages from the live, initialized document, and says whether each went", async () => {
  const queued = vi.fn((_text: string, done: (success: boolean) => void) =>
    done(true),
  );

  const merge = vi.fn<MergeState>((_patch, done) => done(7));
  const report = vi.fn();
  const ran = vi.fn();
  const resized = vi.fn();

  const download = vi.fn();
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
    { merge, send: queued, report, ran, download, resized },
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
  post("muxsy/size", { height: 140 });
  post("ui/notifications/initialized");
  post("agent.send", { agent: "a2" }, 2);
  port.postMessage("not JSON");
  message("x".repeat(30_000));
  message(" ", 4);
  message("live", 5);
  bridge.run("c0", "return 1");
  post("muxsy/merge", { patch: { done: { a: true } } }, 6);
  post("muxsy/error", { error: "boom" });
  await vi.waitFor(() => expect(report).toHaveBeenCalledWith("boom"));
  expect(queued.mock.calls.map(([text]) => text)).toEqual(["live"]);
  post("muxsy/size", { height: 412 });
  bridge.run("c1", "return document.title");
  post("muxsy/ran", { call: "c1", ok: true, value: "Poll" });
  await vi.waitFor(() => expect(ran).toHaveBeenCalledTimes(2));
  expect(ran.mock.calls).toEqual([
    [{ call: "c0", ok: false, error: "The frame has not loaded the widget." }],
    [{ call: "c1", ok: true, value: "Poll" }],
  ]);
  expect(answer).toHaveBeenCalledWith({
    jsonrpc: "2.0",
    method: "muxsy/run",
    params: { call: "c1", code: "return document.title" },
  });
  expect(resized.mock.calls).toEqual([[140], [412]]);
  expect(merge.mock.calls.map(([patch]) => patch)).toEqual([
    { done: { a: true } },
  ]);
  expect(answer).toHaveBeenCalledWith({
    jsonrpc: "2.0",
    id: 6,
    result: { version: 7 },
  });
  await vi.waitFor(() =>
    expect(answer).toHaveBeenCalledWith({ jsonrpc: "2.0", id: 5, result: {} }),
  );
  expect(answer).toHaveBeenCalledWith(
    expect.objectContaining({ id: 4, error: expect.anything() }),
  );

  bridge.close();
  message("closed");
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(queued).toHaveBeenCalledOnce();
  port.close();
});
