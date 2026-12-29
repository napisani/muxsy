import { describe, expect, it } from "bun:test";
import { annotatedMessage, type DiffAnchor } from "./annotation.ts";

describe("annotatedMessage", () => {
  it("names the old path and exact published range on a rename", () => {
    const anchor: DiffAnchor = {
      kind: "diff",
      reviewKey: "review",
      href: "#/changes",
      root: "/repo",
      path: "new",
      previousPath: "old",
      side: "before",
      start: 2,
      end: 2,
      excerpt: "original",
      range: {
        before: "fork",
        after: "tip",
        published: {
          id: "9",
          label: "!9",
          noun: "merge request",
          repository: "org/app",
          head_repository: "fork/app",
          base_line: "parent",
          head_line: "topic",
          base: "new-parent",
          head: "tip",
        },
      },
    };

    const message = annotatedMessage("", [{ id: 1, anchor, body: "Why?" }]);
    expect(message).toContain('"old":2 · merge base · merge request !9');
    expect(message).toContain("Comparison: fork → tip · org/app!9");
  });

  it("keeps the diff path on one line and quotes every line of the excerpt", () => {
    const anchor: DiffAnchor = {
      kind: "diff",
      range: { before: "v1" },
      reviewKey: "review",
      href: "#/changes",
      root: "/repo",
      path: "log\nnotes\r\u2028sample.txt",
      side: "after",
      start: 4,
      end: 5,
      excerpt: "first\r\nsecond\rthird\vfourth\ffifth",
    };

    expect(
      annotatedMessage("One line\nAnother line", [
        { id: 1, anchor, body: "Explain this." },
      ]),
    ).toBe(
      'One line\nAnother line\n\nAnnotations\n\n1. "log\\nnotes\\r\\u2028sample.txt":4–5 · worktree\nComparison: v1 → live worktree\n\n> first\n> second\n> third\n> fourth\n> fifth\n\nAnnotation: Explain this.',
    );
  });
});
