import { describe, expect, it } from "bun:test";
import fixture from "../../../internal/ui/picker/core/testdata/automations.json";
import type { Automation } from "../../api/contracts.ts";
import {
  chartScale,
  creatorText,
  does,
  durationLabel,
  durationMs,
  hostGroups,
  lastText,
  matches,
  nextText,
  stateLabel,
  targetFields,
  trigger,
  workLabel,
} from "./automations.ts";

const now = Date.parse("2026-12-02T12:00:00Z");

function automation(fields: Partial<Automation>): Automation {
  return {
    address: "mbp/review",
    host: "mbp",
    name: "review",
    source: "runtime",
    creator: { kind: "person" },
    missed: "skip",
    cap: 6,
    timeout: "60s",
    ...fields,
  };
}

it("matches the picker’s time and token scales, including small values", () => {
  const time = chartScale(35 * 60_000, false);
  const usage = chartScale(72_000, true);

  expect(time.label(time.half)).toBe("20m");
  expect(time.label(time.half * 2)).toBe("40m");
  expect(usage.label(usage.half)).toBe("40k");
  expect(usage.label(usage.half * 2)).toBe("80k");
  expect(chartScale(120, true).half).toBe(60);
  expect(chartScale(0, false).half).toBe(1);
});

it("does not substitute automation duration or zeros for missing work", () => {
  const run = {
    id: "r1",
    started: "2026-12-02T12:00:00Z",
    trigger: "manual",
    calls: [],
  };

  const agent_work = { duration_ms: 1500 };

  expect(workLabel(run)).toBe("");
  expect(workLabel({ ...run, agent_work })).toBe("Agent time 1.5s");
  expect(
    workLabel({
      ...run,
      agent_work: { ...agent_work, tokens: { input: 0, output: 0 } },
    }),
  ).toBe("Agent time 1.5s · 0 tokens (0 in, 0 out)");
});

it("groups local aliases under this daemon before remote hosts", () => {
  const groups = hostGroups(fixture.automations.map(automation), fixture.self);
  expect(groups.map(({ host, current }) => [host, current])).toEqual([
    ["zeta", true],
    ["alpha", false],
    ["mbp", false],
  ]);
});

it.each(fixture.cases)(
  "matches the picker's automation order for '$query'",
  ({ query, want }) => {
    const jobs = fixture.automations
      .map(automation)
      .filter((job) => matches(job, query, fixture.self));

    const groups = hostGroups(jobs, fixture.self);
    expect(
      groups.flatMap(({ rows }) => rows.map((job) => job.address)),
    ).toEqual(want);
  },
);

it("measures elapsed time independently of the run outcome", () => {
  const run = {
    id: "r1",
    trigger: "schedule",
    started: "2026-12-02T11:59:55Z",
    calls: [],
  };

  expect(durationMs(run, now)).toBe(5000);
  expect(
    durationMs({ ...run, outcome: "skipped", ended: run.started }, now),
  ).toBe(0);
  expect(
    durationLabel(
      durationMs(
        { ...run, outcome: "skipped", ended: "2026-12-02T11:59:59.78Z" },
        now,
      ),
    ),
  ).toBe("4.78s");
  expect(durationLabel(0)).toBe("0s");
  expect(durationLabel(45)).toBe("45ms");
  expect(durationLabel(61_000)).toBe("1m 1s");
});

describe("an automation in words", () => {
  it("says when it runs and what it does, as the picker does", () => {
    expect(
      trigger(
        automation({
          event: { on: "agent.settled", session: "impl", outcome: "ok" },
        }),
      ),
    ).toBe("on agent.settled impl ok");
    expect(
      trigger(
        automation({ schedule: { daily: "09:00", weekdays: ["mon", "fri"] } }),
      ),
    ).toBe("daily 09:00 mon,fri");
    expect(
      trigger(automation({ schedule: { every: "30m", weekdays: [] } })),
    ).toBe("every 30m");
    expect(does(automation({ run: "function" }))).toBe(
      "runs its init.lua program",
    );
    expect(does(automation({ target: { new: "triage" } }))).toBe(
      "prompts a new triage",
    );
  });

  it("shows the launch recipe separately from whether a new agent will start", () => {
    expect(
      targetFields(
        automation({ target: { session: "review", kind: "claude" } }),
      ),
    ).toEqual([
      ["Target", "Session: review"],
      ["Agent", "claude"],
      ["Model", "Default"],
      ["Effort", "Default"],
      ["Launch", "Requires an existing agent (no directory set)."],
    ]);
    expect(targetFields(automation({ run: "function" }))).toEqual([
      ["Launch", "The Lua program decides whether and how to start agents."],
    ]);
  });

  it("says where it stands, when it next runs and how it last ran", () => {
    const run = {
      id: "r1",
      trigger: "schedule",
      started: "2026-12-02T11:00:00Z",
      ended: "2026-12-02T11:01:00Z",
      outcome: "done",
      calls: [],
    };

    expect(stateLabel(automation({ pause: "user" }))).toBe("⏸ paused");
    expect(
      stateLabel(automation({ last_run: { ...run, ended: undefined } })),
    ).toBe("⟳ running");
    expect(
      nextText(automation({ next_due: "2026-12-02T12:30:00Z" }), now),
    ).toBe("in 30m");
    expect(
      nextText(
        automation({ next_due: "2026-12-02T12:30:00Z", pause: "user" }),
        now,
      ),
    ).toBe("—");
    expect(lastText(run, now)).toBe("✓ program finished 1h ago");
    expect(lastText(undefined, now)).toBe("never");
    expect(lastText({ ...run, started: "2026-12-02T11:59:40Z" }, now)).toBe(
      "✓ program finished just now",
    );
  });

  it("names who made it and filters by address, trigger or deed", () => {
    expect(creatorText(automation({ source: "config" }))).toBe(
      "init.lua on mbp",
    );
    expect(
      creatorText(
        automation({
          creator: {
            kind: "agent",
            agent: "a3",
            agent_kind: "claude",
            session: "impl",
          },
        }),
      ),
    ).toBe("agent a3 (claude) in impl");
    expect(
      matches(automation({ schedule: { every: "30m", weekdays: [] } }), "30M"),
    ).toBe(true);
    expect(matches(automation({}), "deploy")).toBe(false);
  });
});
