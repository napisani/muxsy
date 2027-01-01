import { Deferred, Effect, Schema } from "effect";
import { AtomRef } from "effect/reactivity";
import { MalformedReply } from "../../../api/rpc.ts";
import { act, fireEvent, render } from "@testing-library/react";
import { expect, it, vi } from "bun:test";
import { Method, type Automation } from "../../../api/contracts.ts";
import { DaemonStore, type DaemonSnapshot } from "../../../api/daemonStore.ts";
import { href } from "../../../app/route.ts";
import { DaemonContext, type WebDaemon } from "../../../hooks/useDaemon.ts";
import { AutomationDetail } from "./AutomationDetail.tsx";

it("shows the missing target and recovery beside Run now, then clears them on success", () => {
  const store = new DaemonStore();

  const run = {
    id: "r1",
    trigger: "manual",
    started: "2026-12-01T12:00:00Z",
    ended: "2026-12-01T12:01:00Z",
    calls: [],
  };

  const automation: Automation = {
    address: "box/review",
    host: "box",
    name: "review",
    source: "runtime",
    creator: { kind: "person" },
    cap: 6,
    missed: "skip",
    timeout: "60s",
    target: { session: "release" },
    last_run: { ...run, outcome: "failed", reason: "Session not found" },
  };

  const detail = (job: Automation) => (
    <DaemonContext value={store}>
      <AutomationDetail automation={job} now={0} onChanged={() => {}} />
    </DaemonContext>
  );

  const page = render(detail(automation));

  const header = page
    .getByRole("button", { name: "Run now" })
    .closest("header");

  expect(header?.textContent).toContain("Session not found");
  expect(header?.textContent).toContain("“release”");
  expect(
    page.getByRole("link", { name: "Sessions" }).getAttribute("href"),
  ).toBe(href("sessions"));
  expect(page.getByText(/muxsy automation update/)).toBeDefined();

  page.rerender(
    detail({
      ...automation,
      source: "config",
      last_run: { ...run, outcome: "done" },
    }),
  );
  expect(page.queryByText(/Last run failed/)).toBeNull();
  expect(page.getByText("Edit init.lua on box.")).toBeDefined();
  page.unmount();
});

it("does not close another automation when a removal finishes after navigation", async () => {
  const snapshotRef = AtomRef.make<DaemonSnapshot>({
    connection: { state: "live" },
    automations: 0,
    settings: {},
  });

  const removal = Deferred.makeUnsafe<null>();
  const client = new DaemonStore();

  const call = vi
    .spyOn(client, "call")
    .mockImplementation((method, _params, schema) =>
      (method === Method.automationRuns
        ? Effect.succeed({ runs: [] })
        : Deferred.await(removal)
      ).pipe(
        Effect.flatMap(Schema.decodeUnknownEffect(schema)),
        Effect.mapError(
          () => new MalformedReply({ message: "Invalid test response" }),
        ),
      ),
    );

  const store: WebDaemon = {
    snapshotRef,
    call: (method, params, schema) => client.call(method, params, schema),
    pairWith: client.pairWith,
    setSetting: client.setSetting,
    ticket: client.ticket,
  };

  const automation: Automation = {
    address: "box/review",
    host: "box",
    name: "review",
    source: "runtime",
    creator: { kind: "person" },
    cap: 6,
    missed: "skip",
    timeout: "60s",
  };

  location.hash = href("automations", automation.address);

  const page = render(
    <DaemonContext value={store}>
      <AutomationDetail automation={automation} now={0} onChanged={() => {}} />
    </DaemonContext>,
  );

  fireEvent.click(page.getByRole("button", { name: "Remove…" }));
  fireEvent.click(page.getByRole("button", { name: /^Remove$/ }));
  expect(call.mock.calls[0]?.slice(0, 2)).toEqual([
    Method.automationRuns,
    { automation: "box/review" },
  ]);
  expect(call.mock.calls[1]?.slice(0, 2)).toEqual([
    "automation.remove",
    { automation: "box/review" },
  ]);
  page.unmount();
  const destination = href("automations", "peer/review");
  location.hash = destination;
  await act(() => Effect.runPromise(Deferred.succeed(removal, null)));
  expect(location.hash).toBe(destination);
});
