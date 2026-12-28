import { Deferred, Effect, Schema } from "effect";
import type { Send } from "../../api/contracts.ts";
import { ConnectionProblem } from "../../api/rpc.ts";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it, vi } from "bun:test";
import { DaemonStore } from "../../api/daemonStore.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { AnnotationDrafts } from "./Drafts.tsx";
import { useAnnotationDraft, useAnnotationDrafts } from "./draftContext.ts";

it("a late send failure preserves both drafts under their original host and agent", async () => {
  const store = new DaemonStore();
  const reply = Deferred.makeUnsafe<never, ConnectionProblem>();
  const call = vi.spyOn(store, "call").mockReturnValue(Deferred.await(reply));

  const wrapper = ({ children }: { children: ReactNode }) => (
    <DaemonContext value={store}>
      <AnnotationDrafts>{children}</AnnotationDrafts>
    </DaemonContext>
  );

  const { result, rerender } = renderHook(
    ({ address }) => useAnnotationDraft(address),
    { initialProps: { address: "remote/a1" }, wrapper },
  );

  act(() => {
    result.current.editText("Review this.");
    result.current.save({
      anchor: {
        kind: "text",
        href: "#/inbox/remote/a1",
        excerpt: "quote",
        reply: "quote",
        start: 0,
        end: 5,
      },
      body: "why?",
    });
  });
  act(() => result.current.send());
  rerender({ address: "a1" });
  act(() => result.current.editText("local work"));
  await act(() =>
    Effect.runPromise(
      Deferred.fail(reply, new ConnectionProblem({ message: "offline" })),
    ),
  );
  expect(call.mock.calls.map(([method, params]) => [method, params])).toEqual([
    [
      "agent.send",
      {
        agent: "remote/a1",
        text: "Review this.\n\nAnnotations\n\n1. Last reply\n\n> quote\n\nAnnotation: why?",
      },
    ],
  ]);
  expect(result.current).toMatchObject({
    text: "local work",
    annotations: [],
    delivery: { state: "idle" },
  });
  rerender({ address: "remote/a1" });
  expect(result.current).toMatchObject({
    text: "Review this.",
    annotations: [{ body: "why?" }],
    delivery: { state: "failed" },
  });
});

it("reports the accepted send or a connection problem to the requesting plugin", () => {
  const store = new DaemonStore();
  const sent = { id: "m1", agent: "a1", state: "submitted" };
  const call = vi.spyOn(store, "call").mockReturnValue(Effect.succeed(sent));

  const { result } = renderHook(useAnnotationDrafts, {
    wrapper: ({ children }) => (
      <DaemonContext value={store}>
        <AnnotationDrafts>{children}</AnnotationDrafts>
      </DaemonContext>
    ),
  });

  const done = vi.fn();
  act(() =>
    result.current.post("a1", "Walk me through it", { via: "Guide" }, done),
  );
  expect(done).toHaveBeenCalledWith(undefined, sent);

  call.mockReturnValue(
    Effect.fail(new ConnectionProblem({ message: "offline" })),
  );
  act(() => result.current.post("a1", "Try again", { via: "Guide" }, done));
  expect(done).toHaveBeenLastCalledWith("offline");
  expect(result.current.drafts.size).toBe(0);
});

it("keeps a message taken back while another is being sent, takes it back once, and shows a refused post", async () => {
  const store = new DaemonStore();
  const sending = Deferred.makeUnsafe<Send, ConnectionProblem>();
  const removing = Deferred.makeUnsafe<Send, ConnectionProblem>();

  const queued = {
    id: "m1",
    agent: "a1",
    state: "queued",
    message: "Queued earlier",
  };

  vi.spyOn(store, "call").mockImplementation((method, _params, schema) => {
    const reply =
      method === "agent.send"
        ? Deferred.await(sending)
        : Deferred.await(removing);

    return reply.pipe(
      Effect.flatMap((send) =>
        Schema.decodeUnknownEffect(schema)(
          method === "agent.queue" ? { sends: [] } : send,
        ),
      ),
      Effect.catchTag("SchemaError", Effect.die),
    );
  });

  const wrapper = ({ children }: { children: ReactNode }) => (
    <DaemonContext value={store}>
      <AnnotationDrafts>{children}</AnnotationDrafts>
    </DaemonContext>
  );

  const { result } = renderHook(
    () => ({ ...useAnnotationDrafts(), draft: useAnnotationDraft("a1") }),
    { wrapper },
  );

  act(() => result.current.editText("a1", "Sending now"));
  act(() => result.current.send("a1"));
  act(() => {
    result.current.reopen("a1", queued);
    result.current.reopen("a1", queued);
  });
  await act(() =>
    Effect.runPromise(
      Deferred.succeed(removing, { ...queued, state: "removed" }),
    ),
  );
  expect(result.current.draft).toMatchObject({
    text: "Queued earlier",
    delivery: { state: "sending" },
  });
  await act(() =>
    Effect.runPromise(
      Deferred.succeed(sending, { id: "m2", agent: "a1", state: "queued" }),
    ),
  );
  expect(result.current.draft).toMatchObject({
    text: "Queued earlier",
    delivery: { state: "idle" },
  });

  vi.spyOn(store, "call").mockReturnValue(
    Effect.fail(new ConnectionProblem({ message: "offline" })),
  );
  act(() => result.current.post("a1", "From a plugin", { via: "Guide" }));
  expect(result.current.draft).toMatchObject({
    text: "Queued earlier",
    delivery: { state: "failed", problem: "Not sent: offline" },
  });
});
