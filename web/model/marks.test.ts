import { describe, expect, it } from "vitest";
import fixture from "../../internal/ui/picker/core/testdata/marks.json";
import { agent } from "./fixtures.ts";
import { marksFor, SNOOZE_MS } from "./marks.ts";

const now = Date.parse("2026-12-02T12:00:00Z");

describe("marksFor", () => {
  it("makes the mark each picker key makes, from the fixture the Go test reads", () => {
    for (const sample of fixture.cases) {
      const marks = marksFor(agent("a1", { attention: sample.attention }), "a1", now);
      const made = marks.find((mark) => mark.kind === sample.key)?.params.action;
      // The page offers Mark seen only while the agent is unread, which is all it changes.
      const want = sample.key === "seen" && sample.attention.status !== "unread" ? undefined : sample.want;
      expect([sample.name, made]).toEqual([sample.name, want]);
    }
  });

  it("offers nothing for an agent whose host sends no attention", () => {
    expect(marksFor(agent("a1"), "a1", now)).toEqual([]);
  });

  it("marks seen through what was shown, and snoozes for an hour", () => {
    const marks = marksFor(agent("a1", { attention: { status: "unread", returned_at: "2026-12-02T11:00:00Z" } }), "supermicro/a1", now);
    expect(marks[0]?.params).toEqual({ agent: "supermicro/a1", action: "seen", through: "2026-12-02T11:00:00Z" });
    expect(marks.find((mark) => mark.kind === "snooze")?.params.until).toBe(new Date(now + SNOOZE_MS).toISOString());
  });
});
