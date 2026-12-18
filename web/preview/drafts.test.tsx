import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { Reply } from "../components/AgentPanel/Reply.tsx";
import { AnnotationDrafts } from "../components/Annotations/Drafts.tsx";
import { DaemonContext } from "../hooks/useDaemon.ts";
import { CreatePage } from "../pages/new/CreatePage.tsx";
import { MockDaemon } from "./MockDaemon.ts";
import { previewList } from "./data.ts";

it("requires deliberate reuse when a waiting screen changes, even for the same agent", () => {
  const store = new MockDaemon(0);
  const call = vi.spyOn(store, "call");
  const agent = previewList(0).agents[0];

  if (!agent) {
    throw new Error("Missing preview agent");
  }

  const view = (hash: string, waiting = true) => <DaemonContext value={store}>
    <AnnotationDrafts><Reply agent={agent} address={agent.id} waiting={waiting} hash={hash} /></AnnotationDrafts>
  </DaemonContext>;

  const { rerender } = render(view("first"));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "choice" } });
  rerender(view("second"));
  const answer = screen.getByRole("button", { name: "Answer" });
  expect(answer).toHaveProperty("disabled", true);
  expect(screen.getByRole("textbox")).toHaveProperty("readOnly", true);
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" });
  expect(call).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Reuse answer" }));
  expect(answer).toHaveProperty("disabled", false);
  expect(screen.getByRole("textbox")).toHaveProperty("value", "choice");
  rerender(view("third", false));
  expect(screen.getByRole("textbox")).toHaveProperty("value", "");
  expect(screen.getByText("choice")).toBeTruthy();
  expect(call).not.toHaveBeenCalled();
});

it("keeps private prompts and repository choices separate and blocks offline creation", async () => {
  const store = new MockDaemon(0);
  render(<DaemonContext value={store}><CreatePage onCheckout={vi.fn()} /></DaemonContext>);
  const fill = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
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
  expect(screen.getByRole("button", { name: "Create and open" })).toHaveProperty("disabled", true);
  fill("Host", "local");
  await screen.findByRole("option", { name: "storefront" });
  expect(screen.getByLabelText("Prompt")).toHaveProperty("value", "private");
  expect(screen.getByLabelText("Where")).toHaveProperty("value", "/demo/storefront");
  expect(screen.getByLabelText("Name")).toHaveProperty("value", "local-only");
  fill("Host", "studio");
  expect(screen.getByLabelText("Prompt")).toHaveProperty("value", "on studio");
});
