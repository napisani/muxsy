import { Schema } from "effect";
import { describe, expect, it } from "vitest";
import fixture from "../../../internal/ui/picker/core/testdata/order.json";
import { sessionSchema } from "../../api/contracts.ts";
import { session } from "../../model/fixtures.ts";
import { matches, nextSort, parseSort, resolveCategory, sortRows, visibleRows } from "./sessions.ts";

const pr = (number: number) => ({ pull_request: { found: true, number } });

describe("sessions", () => {
  it("filters and sorts the fixture the picker's Go test does", () => {
    const sessions = fixture.sessions.map((row) => Schema.decodeUnknownSync(sessionSchema)(row));

    for (const c of fixture.cases) {
      const got = sortRows(sessions.filter((row) => matches(row, c.query)), parseSort(c.order)).map((row) => row.name);
      expect(got, `${c.order} ${c.query}`).toEqual(c.want);
    }
  });

  it("files a session with no category, or one no longer configured, under the first tab", () => {
    const tabs = ["Active", "PR"];
    expect(resolveCategory(tabs, "pr")).toBe("PR");
    expect(resolveCategory(tabs, undefined)).toBe("Active");
    expect(resolveCategory(tabs, "Gone")).toBe("Active");
  });

  it("filters by name, a remote host's name or a PR number, ignoring case", () => {
    expect(matches(session("Web-App"), "web")).toBe(true);
    expect(matches(session("db", { host: "supermicro" }), "super")).toBe(true);
    expect(matches(session("db"), "local")).toBe(false);
    expect(matches(session("api", { metadata: pr(4127) }), "412")).toBe(true);
  });

  it("sorts by recency, branch, or PR number with PR-less sessions last", () => {
    const a = session("a", { last_attached: "300", metadata: { branch: "zeta", ...pr(0) } });
    const b = session("b", { last_attached: "100", metadata: pr(12) });
    const c = session("c", { last_attached: "200", metadata: { branch: "alpha", ...pr(7) } });
    const d = session("d");
    expect(sortRows([b, d, c, a], "recency").map((row) => row.name)).toEqual(["a", "c", "b", "d"]);
    expect(sortRows([a, b, c, d], "branch").map((row) => row.name)).toEqual(["c", "b", "d", "a"]);
    expect(sortRows([a, b, c, d], "pr-number").map((row) => row.name)).toEqual(["c", "b", "d", "a"]);
  });

  it("cycles the sort and reads an unknown one as recency", () => {
    expect(nextSort("recency")).toBe("branch");
    expect(nextSort("pr-number")).toBe("recency");
    expect(parseSort("PR-Number")).toBe("pr-number");
    expect(parseSort("bogus")).toBe("recency");
  });

  it("shows one tab's visible sessions", () => {
    const rows = visibleRows(
      [session("a", { category: "PR" }), session("b"), session("c", { hidden: true })],
      ["Active", "PR"],
      "Active",
      "",
      "recency",
    );

    expect(rows.map((row) => row.name)).toEqual(["b"]);
  });
});
