import { render } from "@testing-library/react";
import { expect, it } from "bun:test";
import { agent } from "../../model/fixtures.ts";
import { AgentDetails, AgentStatus } from "./AgentDetails.tsx";

const at = "2026-01-01T00:00:00Z";

it("keeps measured zeros and drops missing samples when the displayed run changes", () => {
  const first = agent("first", {
    resources: {
      context: { at, window: 500, used: 500 },
      request: { at, duration_ms: 0 },
      compacted_at: at,
    },
  });

  const second = agent("second", {
    state: "settled",
    outcome: "errored",
    resources: { failure: "rate_limit" },
  });

  const view = render(<AgentDetails agent={first} panelId="details" />);

  expect(view.getByText("~0%")).toBeDefined();
  expect(view.getByText("0 ms")).toBeDefined();
  expect(view.getByText("Last compaction")).toBeDefined();
  expect(view.queryByText("Input tokens")).toBeNull();
  view.rerender(<AgentDetails agent={second} panelId="details" />);
  expect(view.getByText("rate_limit")).toBeDefined();
  expect(view.queryByText("Last request")).toBeNull();
  expect(view.queryByText("Context")).toBeNull();
});

it("does not present restored context as a live estimate", () => {
  const restored = agent("saved", {
    restored: true,
    resources: { context: { at, window: 500, used: 400 } },
  });

  const view = render(<AgentStatus agent={restored} />);

  expect(view.queryByText("~20% left")).toBeNull();
  expect(
    view.getByText("not reported since the daemon restarted"),
  ).toBeDefined();
});
