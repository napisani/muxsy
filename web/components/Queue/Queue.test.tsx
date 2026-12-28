import { Effect, Schema } from "effect";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { expect, it, vi } from "bun:test";
import type { JsonValue } from "../../api/rpc.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { previewList } from "../../preview/data.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { Reply } from "../AgentPanel/Reply.tsx";
import { AnnotationDrafts } from "../Annotations/Drafts.tsx";
import { useAnnotationDrafts } from "../Annotations/draftContext.ts";
import { Queue } from "./Queue.tsx";

function Widget({ address }: { address: string }) {
  const { post } = useAnnotationDrafts();

  return (
    <button
      type="button"
      onClick={() => post(address, "Ship it", { widget: "W1" })}
    >
      Vote
    </button>
  );
}

it("holds typed and widget messages in one queue, each removable or returned to the box", async () => {
  const store = new MockDaemon(0);
  const agent = previewList(0).agents[0];

  let sends: (Record<string, string> & { id: string })[] = [
    {
      id: "m1",
      agent: "a",
      state: "held",
      reason: "the agent is busy",
      from: "a9",
      message: "From a peer",
    },
  ];

  if (!agent) {
    throw new Error("Missing preview agent");
  }

  const params: Record<string, JsonValue> = {};

  const reply = (method: string, input: JsonValue): JsonValue => {
    params[method] = input;

    if (method === "agent.send") {
      const { text, widget } = Object.assign(
        { text: "", widget: undefined },
        input,
      );

      const send: Record<string, string> & { id: string } = {
        id: `m${sends.length + 1}`,
        agent: "a",
        state: "queued",
        message: text,
      };

      if (widget) {
        Object.assign(send, { widget, via: "Poll" });
      }

      sends = [...sends, send];

      return send;
    }

    if (method === "agent.unsend") {
      const { send } = Object.assign({ send: "" }, input);
      sends = sends.filter(({ id }) => id !== send);
    }

    return method === "agent.unsend"
      ? { id: "m1", agent: "a", state: "removed" }
      : { sends };
  };

  vi.spyOn(store, "call").mockImplementation((method, input, schema) =>
    Schema.decodeUnknownEffect(schema)(reply(method, input)).pipe(Effect.orDie),
  );

  render(
    <DaemonContext value={store}>
      <AnnotationDrafts>
        <Queue address={agent.id} />
        <Reply agent={agent} address={agent.id} waiting={false} />
        <Widget address={agent.id} />
      </AnnotationDrafts>
    </DaemonContext>,
  );

  const rows = async (count: number) => {
    await waitFor(() =>
      expect(screen.queryAllByRole("listitem")).toHaveLength(count),
    );

    return screen.queryAllByRole("listitem").map((row) => within(row));
  };

  const [peer] = await rows(1);
  expect(peer?.getByText("Agent a9")).toBeTruthy();
  expect(peer?.queryByRole("button", { name: "Edit" })).toBeNull();

  const box = screen.getByRole("textbox");
  fireEvent.change(box, { target: { value: "Typed" } });
  fireEvent.submit(box);
  await rows(2);
  expect(box).toHaveProperty("value", "");
  fireEvent.click(screen.getByRole("button", { name: "Vote" }));
  const [, typed, voted] = await rows(3);
  expect(voted?.getByText("Poll")).toBeTruthy();

  fireEvent.click(
    typed?.getByRole("button", { name: "Remove message" }) ?? box,
  );
  const [, kept] = await rows(2);
  fireEvent.change(box, { target: { value: "and more" } });
  fireEvent.click(kept?.getByRole("button", { name: "Edit" }) ?? box);
  await rows(1);
  expect(box).toHaveProperty("value", "Ship it\nand more");
  fireEvent.submit(box);
  await rows(2);
  expect(params["agent.send"]).toMatchObject({
    text: "Ship it\nand more",
    widget: "W1",
  });
});

it("lets a person dismiss a message that may not have arrived", async () => {
  const store = new MockDaemon(0);
  const agent = previewList(0).agents[0];

  if (!agent) {
    throw new Error("Missing preview agent");
  }

  let sends = [
    {
      id: "m1",
      agent: "a",
      state: "indeterminate",
      message: "Lost",
      dismissible: true,
    },
  ];

  const reply = (method: string): JsonValue => {
    if (method !== "agent.unsend") {
      return { sends };
    }

    sends = [];

    return { id: "m1", agent: "a", state: "indeterminate" };
  };

  vi.spyOn(store, "call").mockImplementation((method, _input, schema) =>
    Schema.decodeUnknownEffect(schema)(reply(method)).pipe(Effect.orDie),
  );

  render(
    <DaemonContext value={store}>
      <AnnotationDrafts>
        <Queue address={agent.id} />
      </AnnotationDrafts>
    </DaemonContext>,
  );

  fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
  await waitFor(() => expect(screen.queryByRole("listitem")).toBeNull());
});
