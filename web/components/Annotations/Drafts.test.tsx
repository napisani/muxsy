import { Deferred, Effect } from "effect";
import { ConnectionProblem } from "../../api/rpc.ts";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it, vi } from "vitest";
import { DaemonStore } from "../../api/daemonStore.ts";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { AnnotationDrafts } from "./Drafts.tsx";
import { useAnnotationDraft } from "./draftContext.ts";

it("a late send failure preserves both drafts under their original host and agent", async () => {
  const store = new DaemonStore();
  const reply = Deferred.makeUnsafe<never, ConnectionProblem>();
  const call = vi.spyOn(store, "call").mockReturnValue(Deferred.await(reply));
  const wrapper = ({ children }: { children: ReactNode }) => <DaemonContext value={store}><AnnotationDrafts>{children}</AnnotationDrafts></DaemonContext>;
  const { result, rerender } = renderHook(({ address }) => useAnnotationDraft(address), { initialProps: { address: "remote/a1" }, wrapper });
  act(() => {
    result.current.editText("Review this.");
    result.current.save({ anchor: { kind: "text", href: "#/inbox/remote/a1", excerpt: "quote", reply: "quote", start: 0, end: 5 }, body: "why?" });
  });
  act(() => result.current.send());
  rerender({ address: "a1" });
  act(() => result.current.editText("local work"));
  await act(() => Effect.runPromise(Deferred.fail(reply, new ConnectionProblem({ message: "offline" }))));
  expect(call.mock.calls.map(([method, params]) => [method, params])).toEqual([["agent.send", { agent: "remote/a1", text: "Review this.\n\nAnnotations\n\n1. Last reply\n\n> quote\n\nAnnotation: why?" }]]);
  expect(result.current).toMatchObject({ text: "local work", annotations: [], delivery: { state: "idle" } });
  rerender({ address: "remote/a1" });
  expect(result.current).toMatchObject({ text: "Review this.", annotations: [{ body: "why?" }], delivery: { state: "failed" } });
});
