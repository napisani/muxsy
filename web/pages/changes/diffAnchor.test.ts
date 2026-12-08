import { describe, expect, it } from "vitest";
import type { Line } from "./changeModel.ts";
import { anchorDiff } from "./diffAnchor.ts";

const checkout = { href: "#/changes", path: "src.ts", root: "/repo" };
const lines: Line[] = [
  { kind: "same", before: 4, after: 4, text: "context" },
  { kind: "deleted", before: 5, text: "old" },
  { kind: "added", after: 5, text: "new" },
  { kind: "added", after: 6, text: "extra" },
  { kind: "same", before: 6, after: 7, text: "closing" },
];

describe("anchoring diff lines", () => {
  it("uses only the chosen side, including unchanged lines and a backwards range", () => {
    const head = anchorDiff(checkout, lines, { hunk: 0, side: "HEAD", number: 6 }, { hunk: 0, side: "HEAD", number: 4 });
    const worktree = anchorDiff(checkout, lines, { hunk: 0, side: "worktree", number: 4 }, { hunk: 0, side: "worktree", number: 7 });
    expect(head).toEqual({ kind: "diff", ...checkout, side: "HEAD", start: 4, end: 6, excerpt: "context\nold\nclosing" });
    expect(worktree?.excerpt).toBe("context\nnew\nextra\nclosing");
  });

  it("rejects endpoints on different sides or hunks, and ranges that leave the patch", () => {
    const start = { hunk: 0, side: "HEAD", number: 5 } satisfies Parameters<typeof anchorDiff>[2];
    expect(anchorDiff(checkout, lines, start, { ...start, side: "worktree" })).toBeUndefined();
    expect(anchorDiff(checkout, lines, start, { ...start, hunk: 1 })).toBeUndefined();
    expect(anchorDiff(checkout, lines, start, { ...start, number: 8 })).toBeUndefined();
  });
});
