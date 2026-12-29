import { Schema } from "effect";
import { describe, expect, it } from "bun:test";
import fixture from "../../../internal/ui/picker/core/testdata/order.json";
import { sessionSchema } from "../../api/contracts.ts";
import { facets } from "../../model/facet.ts";
import { list, session } from "../../model/fixtures.ts";
import { filterRows, parseSort, sortRows, visibleRows } from "./sessions.ts";

const review = (id: string) => ({ review: { id, label: `#${id}` } });

describe("sessions", () => {
  it("filters and sorts the fixture the picker's Go test does", () => {
    const sessions = fixture.sessions.map((row) =>
      Schema.decodeUnknownSync(sessionSchema)(row),
    );

    for (const c of fixture.cases) {
      const got = filterRows(
        sortRows(sessions, parseSort(c.order)),
        c.query,
      ).map((row) => row.name);

      expect(got, `${c.order} ${c.query}`).toEqual(c.want);
    }
  });

  it("sorts by recency, branch, or review with those without one last", () => {
    const a = session("a", {
      last_attached: "300",
      metadata: { line: "zeta" },
    });

    const b = session("b", { last_attached: "100", metadata: review("12") });

    const c = session("c", {
      last_attached: "200",
      metadata: { line: "alpha", ...review("7") },
    });

    const d = session("d");
    expect(sortRows([b, d, c, a], "recency").map((row) => row.name)).toEqual([
      "a",
      "c",
      "b",
      "d",
    ]);
    expect(sortRows([a, b, c, d], "branch").map((row) => row.name)).toEqual([
      "c",
      "b",
      "d",
      "a",
    ]);
    expect(sortRows([a, b, c, d], "review").map((row) => row.name)).toEqual([
      "c",
      "b",
      "d",
      "a",
    ]);
  });

  it("cycles the sort and reads an unknown one as recency", () => {
    expect(parseSort("Review")).toBe("review");
    expect(parseSort("bogus")).toBe("recency");
  });

  it("shows one tab's visible sessions", () => {
    const rows = visibleRows(
      [
        session("a", { category: "PR" }),
        session("b"),
        session("c", { hidden: true }),
      ],
      facets(list({ categories: ["Active", "PR"] }).facets),
      "Active",
      "",
      "recency",
    );

    expect(rows.map((row) => row.name)).toEqual(["b"]);
  });
});
