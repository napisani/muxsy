import { describe, expect, it } from "bun:test";
import { agent } from "./fixtures.ts";
import fixture from "../../internal/ui/present/testdata/icons.json";
import origins from "../../internal/ui/present/testdata/origin.json";
import windows from "../../internal/ui/present/testdata/windows.json";
import type { Agent } from "../api/contracts.ts";
import {
  displayName,
  contextLeft,
  originText,
  paneProgram,
  stateIcon,
  stateText,
  stateWord,
  windowName,
} from "./present.ts";

it("shows estimated capacity only for a measured context window", () => {
  const at = "2026-01-01T00:00:00Z";

  const left = (used: number, window: number) =>
    contextLeft(agent("a", { resources: { context: { at, used, window } } }));

  expect(contextLeft(agent("a"))).toBeUndefined();
  expect(left(1, 0)).toBeUndefined();
  expect(left(0, 500)?.percent).toBe(100);
  expect(left(1_024, 8_192)).toEqual({
    at,
    used: 1_024,
    window: 8_192,
    remaining: 7_168,
    percent: 88,
  });
  expect(left(501, 500)?.remaining).toBe(0);
});

describe("stateWord", () => {
  it("shortens only an agent not heard from since the daemon restarted", () => {
    expect(stateWord(agent("a", { restored: true }))).toBe("unconfirmed");
    expect(stateText(agent("a", { restored: true }))).toBe(
      "not reported since the daemon restarted",
    );
    expect(stateWord(agent("a", { state: "awaiting_input" }))).toBe(
      "asking a question",
    );
  });
});

describe("displayName", () => {
  it("drops the private-use icons only a Nerd Font draws, keeping the name", () => {
    expect(displayName("\uf418 lendy-v2-spike")).toBe("lendy-v2-spike");
    expect(displayName("web")).toBe("web");
    expect(displayName("\uf418")).toBe("\uf418");
  });
});

describe("stateIcon", () => {
  it("draws each state with the picker's icon, from the fixture the Go test reads", () => {
    for (const sample of fixture.cases) {
      const fields: Partial<Agent> = sample.agent;
      expect([sample.agent, stateIcon(agent("a", fields))]).toEqual([
        sample.agent,
        sample.icon,
      ]);
    }
  });
});

describe("originText", () => {
  it("shows who started an agent and its labels, from the fixture the Go test reads", () => {
    for (const sample of origins.cases) {
      // SAFETY: the fixture's labels are strings; JSON typing infers each case's own keys instead.
      const fields = sample.agent as Pick<Agent, "initiator" | "labels">;
      expect([sample.agent, originText(fields)]).toEqual([
        sample.agent,
        sample.origin,
      ]);
    }
  });
});

describe("windowName and paneProgram", () => {
  it("name a window or pane after its agent, from the fixture the Go test reads", () => {
    const agents = windows.agents.map((sample) => agent(sample.id, sample));

    for (const sample of windows.cases) {
      const pane = sample.window.panes[0];
      expect([
        sample.name,
        windowName(sample.host, sample.window, agents),
        pane ? paneProgram(sample.host, pane, agents) : undefined,
      ]).toEqual([sample.name, sample.window_name, sample.program]);
    }
  });
});
