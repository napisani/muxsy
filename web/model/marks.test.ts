import { describe, expect, it } from "bun:test";
import fixture from "../../internal/ui/picker/core/testdata/marks.json";
import { agent } from "./fixtures.ts";
import { marksFor, seenOnOpen, SNOOZE_MS } from "./marks.ts";

const now = Date.parse("2026-12-02T12:00:00Z");

describe("marksFor", () => {
  it("makes the mark each picker key makes, from the fixture the Go test reads", () => {
    for (const sample of fixture.cases) {
      const shown = agent("a1", { attention: sample.attention });
      const marks = marksFor(shown, "a1", now);

      const made =
        sample.key === "seen"
          ? seenOnOpen(shown, "a1")?.action
          : marks.find((mark) => mark.kind === sample.key)?.params.action;

      const want =
        sample.key === "seen" && sample.attention.status !== "unread"
          ? undefined
          : sample.want;

      expect([sample.name, made]).toEqual([sample.name, want]);
    }
  });

  it("acknowledges only the same results eligible for Mark all seen", () => {
    for (const { status, reason, seen } of fixture.bulk) {
      const shown = agent("a1", {
        attention: { status, reason, returned_at: "2026-12-02T11:00:00Z" },
      });

      expect(Boolean(seenOnOpen(shown, "a1"))).toBe(seen);
    }
  });

  it("offers nothing for an agent whose host sends no attention", () => {
    expect(marksFor(agent("a1"), "a1", now)).toEqual([]);
  });

  it("marks seen through what was shown, and snoozes for an hour", () => {
    const shown = agent("a1", {
      attention: { status: "unread", returned_at: "2026-12-02T11:00:00Z" },
    });

    const marks = marksFor(shown, "supermicro/a1", now);
    expect(seenOnOpen(shown, "supermicro/a1")).toEqual({
      agent: "supermicro/a1",
      action: "seen",
      through: "2026-12-02T11:00:00Z",
    });
    expect(marks.find((mark) => mark.kind === "snooze")?.params.until).toBe(
      new Date(now + SNOOZE_MS).toISOString(),
    );
  });
});
