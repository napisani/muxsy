import { describe, expect, it } from "vitest";
import { annotatedMessage, type DiffAnchor } from "./annotation.ts";

describe("annotatedMessage", () => {
  it("keeps the diff path on one line and quotes every line of the excerpt", () => {
    const anchor: DiffAnchor = {
      kind: "diff", href: "#/changes", root: "/repo", path: "log\nnotes\r\u2028sample.txt",
      side: "worktree", start: 4, end: 5, excerpt: "first\r\nsecond\rthird",
    };
    expect(annotatedMessage("One line\nAnother line", [{ id: 1, anchor, body: "Explain this." }])).toBe(
      'One line\nAnother line\n\nAnnotations\n\n1. "log\\nnotes\\r\\u2028sample.txt":4–5 · worktree\n\n> first\n> second\n> third\n\nAnnotation: Explain this.',
    );
  });
});
