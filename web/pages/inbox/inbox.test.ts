import { Schema } from "effect";
import { describe, expect, it } from "bun:test";
import marks from "../../../internal/ui/picker/core/testdata/marks.json";
import fixture from "../../../internal/ui/present/testdata/inbox.json";
import { sessionListSchema, type Agent } from "../../api/contracts.ts";
import { facets } from "../../model/facet.ts";
import { agent, list, session } from "../../model/fixtures.ts";
import { bulkMarks, filterInbox, inbox, rowFacets, what } from "./inbox.ts";

const attention = (status: string, returned: string, more = {}) => ({
  status,
  returned_at: returned,
  ...more,
});

describe("inbox", () => {
  it.each(marks.bulk)(
    "bulk marks for $status / $reason match the picker",
    ({ status, reason, seen, settle }) => {
      const through = "2026-11-29T09:00:00.000002Z";

      const rows = inbox(
        list({
          agents: [
            agent("a1", {
              host: "beta",
              attention: attention(status, through, { reason }),
            }),
          ],
        }),
      );

      expect(bulkMarks(rows, "seen")).toEqual(
        seen ? [{ agent: "beta/a1", action: "seen", through }] : [],
      );
      expect(bulkMarks(rows, "settle")).toEqual(
        settle ? [{ agent: "beta/a1", action: "settle", through }] : [],
      );
    },
  );

  it.each(fixture.cases)(
    "filters and orders the shared fixture for $query",
    ({ query, want }) => {
      const rows = inbox(
        Schema.decodeUnknownSync(sessionListSchema)(fixture.list),
      );

      expect(filterInbox(rows, query).map((row) => row.address)).toEqual(want);
    },
  );

  it("groups by category within each attention section as the picker does", () => {
    const list = Schema.decodeUnknownSync(sessionListSchema)(fixture.list);
    const rules = facets(list.facets);

    const grouped = [...Map.groupBy(inbox(list), (row) => row.section)].flatMap(
      ([, members]) => rules.group(members, rowFacets, "category"),
    );

    expect(
      grouped.flatMap((group) =>
        group.rows.map((row) => ({
          address: row.address,
          category: group.title,
        })),
      ),
    ).toEqual(fixture.grouped);
  });

  it("puts pinned agents above the rest, which read in order, the latest to return first", () => {
    const rows = inbox(
      list({
        agents: [
          agent("idle", {
            attention: attention("idle", "2026-12-01T09:00:00Z"),
          }),
          agent("old", {
            attention: attention("needs_you", "2026-12-01T09:00:00Z"),
          }),
          agent("new", {
            attention: attention("needs_you", "2026-12-01T10:00:00Z"),
          }),
          agent("pin", {
            attention: attention("settled", "2026-12-01T08:00:00Z", {
              pinned: true,
            }),
          }),
          agent("done", {
            attention: attention("unread", "2026-12-01T10:30:00Z"),
          }),
          agent("busy", {
            attention: attention("working", "2026-12-01T10:40:00Z"),
          }),
        ],
      }),
    );

    expect(rows.map((row) => row.agent.id)).toEqual([
      "pin",
      "new",
      "old",
      "done",
      "busy",
      "idle",
    ]);
  });

  it("places an agent in the session showing its pane on its own host", () => {
    const here = session("web");
    const there = session("web", { host: "supermicro", short_id: "s-remote" });

    const rows = inbox(
      list({
        all: [here, there],
        agents: [agent("web", { host: "supermicro" })],
      }),
    );

    expect(rows[0]?.session).toBe(there);
    expect(rows[0]?.address).toBe("supermicro/web");
  });

  it("marks work only once no agent in the session is working", () => {
    const shared = session("web", { metadata: { work: { ahead: 1 } } });

    const marked = (state: string) =>
      inbox(
        list({
          all: [shared],
          agents: [
            agent("idle", { state: "settled", pane: "%web" }),
            agent("other", { state, pane: "%web" }),
          ],
        }),
      ).map((row) => row.onlyHere.length);

    expect(marked("working")).toEqual([0, 0]);
    expect(marked("settled")).toEqual([1, 1]);
  });
});

describe("what", () => {
  const now = Date.parse("2026-12-01T10:20:00Z");
  it("says what the agent needs and how long ago, as the picker does", () => {
    const row = (more: Partial<Agent>) => ({
      agent: agent("a", more),
      section: "",
      address: "a",
      onlyHere: [],
    });

    expect(
      what(
        row({
          state: "awaiting_approval",
          attention: attention("needs_you", "2026-12-01T10:16:00Z", {
            reason: "asking",
          }),
        }),
        now,
      ),
    ).toEqual({ text: "waiting for approval", age: "4m" });
    expect(
      what(
        row({
          state: "settled",
          attention: attention("needs_you", "2026-12-01T10:00:00Z", {
            reason: "failed",
          }),
        }),
        now,
      ),
    ).toEqual({ text: "its turn failed", age: "20m" });
    expect(
      what(
        row({
          state: "settled",
          attention: attention("unread", "2026-12-01T08:20:00Z"),
        }),
        now,
      ),
    ).toEqual({ text: "finished", age: "2h" });
  });
});
