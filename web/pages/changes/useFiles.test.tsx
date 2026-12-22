import { renderHook, waitFor } from "@testing-library/react";
import { Effect, Schema } from "effect";
import { expect, it } from "vitest";
import { Method, sessionSearchSchema } from "../../api/contracts.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { DaemonContext, type WebDaemon } from "../../hooks/useDaemon.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { useFiles } from "./useFiles.ts";

it("cancels the matching remote scan on Stop, query replacement and unmount", async () => {
  const calls: { method: string; params: JsonValue }[] = [];
  const daemon: WebDaemon = new MockDaemon(0);

  const original = daemon.call.bind(daemon);

  daemon.call = (method, params, schema) => Effect.sync(() => { calls.push({ method, params }); }).pipe(
    Effect.andThen(method === Method.search ? Effect.never : original(method, params, schema)),
  );

  const first = { host: "studio", query: "first" };
  const second = { host: "studio", query: "second" };

  type Input = { params: typeof first | null };

  const initialProps: Input = { params: first };

  const view = renderHook(({ params }) => useFiles(Method.search, params, sessionSearchSchema, 0), {
    initialProps,
    wrapper: ({ children }) => <DaemonContext value={daemon}>{children}</DaemonContext>,
  });

  await waitFor(() => expect(calls).toHaveLength(1));
  view.rerender({ params: null });
  await waitFor(() => expect(calls).toHaveLength(2));
  view.rerender({ params: first });
  await waitFor(() => expect(calls).toHaveLength(3));
  view.rerender({ params: second });
  await waitFor(() => expect(calls).toHaveLength(5));
  view.unmount();
  await waitFor(() => expect(calls).toHaveLength(6));

  for (const i of [0, 2, 4]) {
    const params = Schema.decodeUnknownSync(Schema.Struct({ search_id: Schema.String }))(calls[i]?.params);

    expect(calls[i]?.method).toBe(Method.search);
    expect(calls[i + 1]).toEqual({ method: Method.cancelSearch, params: { host: "studio", search_id: params.search_id } });
  }
});
