import type { ReviewGuide, SessionChanges } from "@muxsy/sdk";
import { act, renderHook } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "bun:test";
import { useState, type ReactNode } from "react";
import type {
  Anchor,
  DiffAnchor,
} from "../../components/Annotations/annotation.ts";
import { ToolsContext } from "../../components/Annotations/annotationTools.ts";
import { AnnotationDrafts } from "../../components/Annotations/Drafts.tsx";
import { DaemonContext } from "../../hooks/useDaemon.ts";
import { session } from "../../model/fixtures.ts";
import { MockDaemon } from "../../preview/MockDaemon.ts";
import { useReview } from "./useReview.ts";

const patch = "@@ -1 +1 @@\n-before\n+after\n";

const changes: SessionChanges = {
  root: "/repo",
  unsearched: 0,
  review: {
    handle: "h",
    key: "k",
    comparison: "worktree",
    before: "abc",
    live: true,
  },
  files: [
    { path: "a.ts", status: "modified", patch },
    { path: "b.md", status: "modified", patch: "" },
    { path: "c.ts", status: "modified", patch },
  ],
};

const annotation = (path: string, reviewKey = "k"): DiffAnchor => ({
  kind: "diff",
  reviewKey,
  root: "/repo",
  path,
  range: { before: "abc" },
  side: "after",
  start: 1,
  end: 1,
  excerpt: "after",
  href: "#",
});

const guide = (
  spot: ReviewGuide["spot"],
  onLeave: ReviewGuide["onLeave"] = () => {},
): ReviewGuide => ({
  label: "Steps",
  steps: () => null,
  bar: () => null,
  intro: null,
  notes: new Map(),
  tags: new Map(),
  spot,
  onLeave,
});

/** A review as the page has it, after following an annotation where one is given. */
function reading(
  initialProps: { path?: string; guide?: ReviewGuide } = {},
  { compact = false, jump }: { compact?: boolean; jump?: Anchor } = {},
) {
  const store = new MockDaemon(0);

  function Wrapper({ children }: { children: ReactNode }) {
    const [followed, follow] = useState(jump);

    return (
      <DaemonContext value={store}>
        <AnnotationDrafts>
          <ToolsContext
            value={{
              enabled: true,
              open: () => {},
              jump: followed,
              clearJump: () => follow(undefined),
            }}
          >
            {children}
          </ToolsContext>
        </AnnotationDrafts>
      </DaemonContext>
    );
  }

  const { result, rerender } = renderHook(
    (props) =>
      useReview({
        session: session("review"),
        pane: "%1",
        base: changes,
        compact,
        ...props,
      }),
    { initialProps, wrapper: Wrapper },
  );

  return {
    get now() {
      return result.current;
    },
    /** What is read: the file, and the files the filters keep. */
    get at() {
      const { reading, files } = result.current;

      return [reading, files.map(({ path }) => path).join(" ")];
    },
    file(path: string) {
      const file = result.current.total.find((entry) => entry.path === path);

      if (!file) {
        throw new Error(`no ${path}`);
      }

      return file;
    },
    does: (action: (review: ReturnType<typeof useReview>) => void) =>
      act(() => action(result.current)),
    rerender,
  };
}

beforeEach(() => localStorage.clear());

it("opens on the first file, or the one the page's link names, whatever was filtered", () => {
  const review = reading();
  expect(review.at).toEqual(["a.ts", "a.ts b.md c.ts"]);

  review.does(({ filter, filters }) => filter({ ...filters, name: "a.ts" }));
  expect(review.at).toEqual(["a.ts", "a.ts"]);

  review.rerender({ path: "c.ts" });
  expect(review.at).toEqual(["c.ts", "a.ts b.md c.ts"]);

  review.rerender({ path: "gone.ts" });
  expect(review.now.current).toBeUndefined();
  expect(review.now.emptyNote).toContain("gone.ts has no changes");
});

it("shows an annotation's file past the filters, until the reader picks another", () => {
  const review = reading({ path: "b.md" }, { jump: annotation("c.ts") });
  expect(review.at[0]).toBe("c.ts");
  expect(review.now.placeIn(review.file("c.ts")).jump).toBeDefined();

  review.does(({ pick }) => pick("a.ts"));
  expect(review.at[0]).toBe("a.ts");
  expect(review.now.placeIn(review.file("c.ts")).jump).toBeUndefined();
});

it("says when an annotation belongs to another comparison or a file that is gone", () => {
  expect(reading().now.missing).toBe(false);
  expect(reading({}, { jump: annotation("a.ts") }).now.missing).toBe(false);
  expect(reading({}, { jump: annotation("z.ts") }).now.missing).toBe(true);

  expect(reading({}, { jump: annotation("a.ts", "old") }).now.missing).toBe(
    true,
  );
});

it("goes where a guide sends the reader, and tells it when they leave", () => {
  const left = vi.fn();
  const review = reading({ guide: guide({}, left) });

  review.does(({ filter, filters }) => filter({ ...filters, name: "a.ts" }));
  review.rerender({ guide: guide({ path: "c.ts", note: "1.0" }, left) });
  // No filter hides the guide's file.
  expect(review.at).toEqual(["c.ts", "a.ts c.ts"]);
  expect(review.now.placeIn(review.file("c.ts")).spot?.note).toBe("1.0");
  expect(left).not.toHaveBeenCalled();

  review.does(({ pick }) => pick("a.ts"));
  expect(left).toHaveBeenCalledTimes(1);
});

it("moves past a file's last hunk to the next file that has one", () => {
  const review = reading();

  review.does(({ moveHunk }) => moveHunk("a.ts", 1));
  expect(review.at[0]).toBe("c.ts");
  expect(review.now.placeIn(review.file("c.ts")).edge?.edge).toBe("first");

  review.does(({ moveHunk }) => moveHunk("c.ts", 1));
  expect(review.at[0]).toBe("c.ts");

  review.does(({ moveHunk }) => moveHunk("c.ts", -1));
  expect(review.now.placeIn(review.file("a.ts")).edge?.edge).toBe("last");

  review.does(({ pick }) => pick("a.ts"));
  expect(review.now.placeIn(review.file("a.ts")).edge).toBeUndefined();
});

it("unfolds a file the reader goes to", () => {
  const review = reading({ guide: guide({}) });
  const folded = (path: string) => review.now.placeIn(review.file(path)).folded;

  review.does(({ fold }) => fold(new Set(["a.ts", "b.md", "c.ts"])));
  expect(folded("a.ts")).toBe(true);

  review.does(({ pick }) => pick("a.ts"));
  review.rerender({ guide: guide({ path: "c.ts" }) });
  expect([folded("a.ts"), folded("b.md"), folded("c.ts")]).toEqual([
    false,
    true,
    false,
  ]);
});

it("remembers the files marked viewed, and offers the next that is not", () => {
  const review = reading();
  expect(review.now.unviewed?.path).toBe("b.md");

  review.does(({ toggleViewed }) => toggleViewed(review.file("b.md")));
  expect(review.now.unviewed?.path).toBe("c.ts");
  expect(reading().now.unviewed?.path).toBe("c.ts");

  review.does(({ toggleViewed }) => toggleViewed(review.file("b.md")));
  expect(reading().now.unviewed?.path).toBe("b.md");
});

it("covers a small screen with the list for one choice at a time", () => {
  const review = reading({}, { compact: true });
  expect(review.now.list.open).toBe(false);

  for (const leave of [
    () => review.does(({ pick }) => pick("b.md")),
    () => review.rerender({ path: "c.ts" }),
    () => review.rerender({ path: "c.ts", guide: guide({ path: "a.ts" }) }),
  ]) {
    review.does(({ list }) => list.toggle());
    expect(review.now.list.open).toBe(true);
    leave();
    expect(review.now.list.open).toBe(false);
  }
});

it("opens the list over an annotation at the file it was in", () => {
  const review = reading({}, { compact: true, jump: annotation("c.ts") });

  review.does(({ list }) => list.toggle());
  expect(review.now.list.open).toBe(true);
  expect(review.now.missing).toBe(false);
  expect(review.at[0]).toBe("c.ts");
});
