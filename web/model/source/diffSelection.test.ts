import * as fc from "fast-check";
import { expect, it } from "bun:test";
import { describeFile } from "./changeModel.ts";
import { anchorDiff } from "./diffAnchor.ts";

const line = fc.oneof(
  fc.constantFrom("", "---", "+++", "@@", "\\ No newline at end of file"),
  fc.stringMatching(/^[^\r\n]{0,40}$/),
);

const block = fc.array(line, { maxLength: 5 });

const checkout = {
  range: { before: "v1" },
  reviewKey: "review",
  path: "file",
  root: "/repo",
  href: "#/changes",
};

it("quotes exactly the selected source lines after parsing a replacement hunk", () => {
  fc.assert(
    fc.property(
      block,
      block,
      block,
      block,
      fc.nat(50),
      fc.nat(50),
      (prefix, removed, added, suffix, a, b) => {
        const oldLines = [...prefix, ...removed, ...suffix];
        const newLines = [...prefix, ...added, ...suffix];

        const patch = [
          `@@ -${oldLines.length ? 1 : 0},${oldLines.length} +${newLines.length ? 1 : 0},${newLines.length} @@`,
          ...prefix.map((s) => " " + s),
          ...removed.map((s) => "-" + s),
          ...added.map((s) => "+" + s),
          ...suffix.map((s) => " " + s),
        ].join("\n");

        const [hunk] = describeFile({
          path: checkout.path,
          patch,
          status: "modified",
        }).hunks;

        if (!hunk) {
          throw new Error("missing hunk");
        }

        for (const side of ["before", "after"] as const) {
          const source = side === "before" ? oldLines : newLines;

          if (source.length === 0) {
            continue;
          }

          const first = Math.min(a % source.length, b % source.length);
          const last = Math.max(a % source.length, b % source.length);

          const anchor = anchorDiff(
            checkout,
            hunk.lines,
            { hunk: 0, side, number: last + 1 },
            { hunk: 0, side, number: first + 1 },
          );

          expect(anchor).toEqual({
            kind: "diff",
            ...checkout,
            side,
            start: first + 1,
            end: last + 1,
            excerpt: source.slice(first, last + 1).join("\n"),
          });
        }
      },
    ),
  );
});
