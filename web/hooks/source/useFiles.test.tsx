import { renderHook, waitFor } from "@testing-library/react";
import { Effect, Schema } from "effect";
import { expect, it } from "bun:test";
import { Method } from "../../api/contracts.ts";
import type { JsonValue } from "../../api/rpc.ts";
import { DaemonContext, type WebDaemon } from "../../hooks/useDaemon.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { useSearch } from "./useFiles.ts";

it("cancels the matching remote scan on Stop, query replacement and unmount", async () => {
  const calls: { method: string; params: JsonValue }[] = [];
  const daemon: WebDaemon = new MockDaemon(0);

  const original = daemon.call.bind(daemon);

  daemon.call = (method, params, schema) =>
    Effect.sync(() => {
      calls.push({ method, params });
    }).pipe(
      Effect.andThen(
        method === Method.search
          ? Effect.never
          : original(method, params, schema),
      ),
    );

  const source = { host: "studio", session: "s1", pane: "%1", checkout: "c1" };
  const first = { query: "first" };
  const second = { query: "second" };

  type Input = { params: typeof first | null };

  const initialProps: Input = { params: first };

  const view = renderHook(({ params }) => useSearch(source, params, 0), {
    initialProps,
    wrapper: ({ children }) => (
      <DaemonContext value={daemon}>{children}</DaemonContext>
    ),
  });

  await waitFor(() => expect(calls).toHaveLength(1));
  view.rerender({ params: { ...first } });
  view.rerender({ params: null });
  await waitFor(() => expect(calls).toHaveLength(2));
  view.rerender({ params: first });
  await waitFor(() => expect(calls).toHaveLength(3));
  view.rerender({ params: second });
  await waitFor(() => expect(calls).toHaveLength(5));
  view.unmount();
  await waitFor(() => expect(calls).toHaveLength(6));

  for (const i of [0, 2, 4]) {
    const params = Schema.decodeUnknownSync(
      Schema.Struct({ search_id: Schema.String }),
    )(calls[i]?.params);

    expect(calls[i]?.method).toBe(Method.search);
    expect(calls[i + 1]).toEqual({
      method: Method.cancelSearch,
      params: { host: "studio", search_id: params.search_id },
    });
  }
});

it("keeps concurrent scans separate even with identical text and pane ids", async () => {
  const events: { method: string; host: string; search_id: string }[] = [];
  const daemon: WebDaemon = new MockDaemon(0);

  const decode = Schema.decodeUnknownSync(
    Schema.Struct({ host: Schema.String, search_id: Schema.String }),
  );

  daemon.call = (method, params) =>
    Effect.sync(() => {
      events.push({ method, ...decode(params) });
    }).pipe(Effect.andThen(Effect.never));

  const mounted = (host: string) =>
    renderHook(
      () =>
        useSearch(
          { host, session: "s1", pane: "%1", checkout: "same" },
          { query: "hello" },
          0,
        ),
      {
        wrapper: ({ children }) => (
          <DaemonContext value={daemon}>{children}</DaemonContext>
        ),
      },
    );

  const first = mounted("studio");
  const second = mounted("local");
  await waitFor(() => expect(events).toHaveLength(2));
  const studio = events.find((event) => event.host === "studio");
  const local = events.find((event) => event.host === "local");

  if (!studio || !local) {
    throw new Error("Both hosts must have received the search");
  }

  expect(studio.search_id).not.toBe(local.search_id);
  first.unmount();
  await waitFor(() =>
    expect(events.at(-1)).toEqual({ ...studio, method: Method.cancelSearch }),
  );
  second.unmount();
  await waitFor(() =>
    expect(events.at(-1)).toEqual({ ...local, method: Method.cancelSearch }),
  );
});

it("reports a new scan as pending when returning to a completed query", async () => {
  const daemon: WebDaemon = new MockDaemon(0);
  const call = daemon.call.bind(daemon);

  const source = {
    host: "local",
    session: "s1",
    pane: "%1",
    checkout: "preview",
  };

  let scans = 0;

  daemon.call = (method, params, schema) => {
    if (method === Method.search && ++scans > 1) {
      return Effect.never;
    }

    return call(method, params, schema);
  };

  const view = renderHook(
    (query) =>
      useSearch(
        source,
        { query, regex: false, sensitive: false, include: "", exclude: "" },
        0,
      ),
    {
      initialProps: "first",
      wrapper: ({ children }) => (
        <DaemonContext value={daemon}>{children}</DaemonContext>
      ),
    },
  );

  await waitFor(() => expect(view.result.current).toHaveProperty("data"));
  view.rerender("other");
  view.rerender("first");
  expect(view.result.current).toBeUndefined();
  await waitFor(() => expect(scans).toBe(2));
  expect(view.result.current).toBeUndefined();
  view.unmount();
});
