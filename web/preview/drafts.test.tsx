import { fireEvent, render, screen, within } from "@testing-library/react";
import { Effect } from "effect";
import { expect, it, vi } from "bun:test";
import { routeOf } from "../app/route-fragment.ts";
import { RegistryContext, collect } from "../extensions/registry.ts";
import { session } from "../model/fixtures.ts";
import { InboxPage } from "../pages/inbox/InboxPage.tsx";
import changes from "../plugins/changes/index.ts";
import files from "../plugins/files/index.ts";
import { Reply } from "../components/AgentPanel/Reply.tsx";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import { DaemonContext } from "../hooks/useDaemon.ts";
import { CreatePage } from "../pages/new/CreatePage.tsx";
import { MockDaemon } from "./MockDaemon.ts";
import { previewList } from "./data.ts";

it("shows the agent, project, pull request and checks in the Inbox row", () => {
  render(
    <DaemonContext value={new MockDaemon(0)}>
      <AnnotationDrafts>
        <InboxPage />
      </AnnotationDrafts>
    </DaemonContext>,
  );

  const row = within(
    screen.getByRole("link", { name: /Checkout accessibility/ }),
  );

  expect(row.getByRole("img", { name: "claude" })).toBeTruthy();
  expect(row.getByText("#142")).toBeTruthy();
  expect(row.getByRole("img", { name: "checks pending" })).toBeTruthy();
  expect(row.getByText(/storefront · checkout-a11y/)).toBeTruthy();
});

it("keeps Inbox actions on the displayed session when a hidden session shares the pane", () => {
  const list = previewList(0);
  const registry = collect([files, changes]);

  if (!registry.ok) {
    throw new Error(registry.problem);
  }

  const shown = session("search");
  const hidden = session("hidden", { hidden: true, windows: shown.windows });
  const store = new MockDaemon(0, { ...list, all: [...list.all, hidden] });
  render(
    <DaemonContext value={store}>
      <RegistryContext value={registry.registry}>
        <AnnotationDrafts>
          <InboxPage selected="search" />
        </AnnotationDrafts>
      </RegistryContext>
    </DaemonContext>,
  );
  expect(
    screen.getByRole("heading", { name: "Search results layout" }),
  ).toBeTruthy();

  for (const name of ["Changes", "Files"]) {
    const link = screen.getByRole("link", { name });
    expect(routeOf(link.getAttribute("href") ?? "")).toMatchObject({
      selected: "local/s-search",
      pane: "%search",
      fromAgent: "search",
    });
  }
});

it("says that another host's terminal is read-only, and offers its message box", async () => {
  const store = new MockDaemon(0);
  Effect.runSync(store.setSetting("inbox_view", "terminal"));
  render(
    <DaemonContext value={store}>
      <AnnotationDrafts>
        <InboxPage selected="studio/docs" />
      </AnnotationDrafts>
    </DaemonContext>,
  );
  expect(
    await screen.findByText(/To type in this terminal, open muxsy on studio/),
  ).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Message the agent" }));
  expect(
    await screen.findByRole("textbox", { name: /^Message / }),
  ).toBeTruthy();
});

it("requires deliberate reuse when a waiting screen changes, even for the same agent", () => {
  const store = new MockDaemon(0);
  const call = vi.spyOn(store, "call");
  const agent = previewList(0).agents[0];

  if (!agent) {
    throw new Error("Missing preview agent");
  }

  const view = (hash: string, waiting = true) => (
    <DaemonContext value={store}>
      <AnnotationDrafts>
        <Reply agent={agent} address={agent.id} waiting={waiting} hash={hash} />
      </AnnotationDrafts>
    </DaemonContext>
  );

  const { rerender } = render(view("first"));
  fireEvent.change(screen.getByRole("textbox"), {
    target: { value: "choice" },
  });
  rerender(view("second"));
  const answer = screen.getByRole("button", { name: "Answer" });
  expect(answer).toHaveProperty("disabled", true);
  expect(screen.getByRole("textbox")).toHaveProperty("readOnly", false);
  fireEvent.change(screen.getByRole("textbox"), {
    target: { value: "choice two" },
  });
  expect(answer).toHaveProperty("disabled", true);
  rerender(view(""));
  expect(screen.getByRole("textbox")).toHaveProperty("readOnly", false);
  expect(answer).toHaveProperty("disabled", true);
  rerender(view("second"));
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" });
  expect(call).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Reuse answer" }));
  expect(answer).toHaveProperty("disabled", false);
  expect(screen.getByRole("textbox")).toHaveProperty("value", "choice two");
  rerender(view("third", false));
  expect(screen.getByRole("textbox")).toHaveProperty("value", "");
  expect(screen.getByText("choice two")).toBeTruthy();
  expect(call).not.toHaveBeenCalled();
});

it("keeps private prompts and repository choices separate and blocks offline creation", async () => {
  const store = new MockDaemon(0);
  render(
    <DaemonContext value={store}>
      <CreatePage onCheckout={vi.fn()} />
    </DaemonContext>,
  );

  const fill = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });

  await screen.findByRole("option", { name: "storefront" });
  fill("Where", "/demo/storefront");
  fill("Name", "local-only");
  fill("Prompt", "private");
  fill("Host", "studio");
  expect(screen.getByLabelText("Name")).toHaveProperty("value", "");
  expect(screen.getByLabelText("Prompt")).toHaveProperty("value", "");
  expect(screen.getByLabelText("Where")).toHaveProperty("value", "");
  fill("Prompt", "on studio");
  fill("Host", "lab");
  expect(
    screen.getByRole("button", { name: "Create and open" }),
  ).toHaveProperty("disabled", true);
  fill("Host", "local");
  await screen.findByRole("option", { name: "storefront" });
  expect(screen.getByLabelText("Prompt")).toHaveProperty("value", "private");
  expect(screen.getByLabelText("Where")).toHaveProperty(
    "value",
    "/demo/storefront",
  );
  expect(screen.getByLabelText("Name")).toHaveProperty("value", "local-only");
  fill("Host", "studio");
  expect(screen.getByLabelText("Prompt")).toHaveProperty("value", "on studio");
});
