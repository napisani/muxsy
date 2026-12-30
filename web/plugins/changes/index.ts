import { lazy } from "react";
import type { Plugin } from "@muxsy/sdk";

export default {
  id: "muxsy.changes",
  sdk: 1,
  view: {
    title: "Changes",
    help: "Compare changes that are uncommitted or published. Ctrl/⌘+P finds a changed file.",
    render: lazy(() =>
      import("./ChangesPage.tsx").then(({ Changes }) => ({ default: Changes })),
    ),
  },
  parts: {
    "muxsy.changes/review": lazy(() =>
      import("./ChangesPage.tsx").then(({ Review }) => ({ default: Review })),
    ),
    "muxsy.changes/tree": lazy(() =>
      import("./FileSelector.tsx").then(({ ChangedTree }) => ({
        default: ChangedTree,
      })),
    ),
    "muxsy.changes/reader": lazy(() =>
      import("./Patch.tsx").then(({ Patch }) => ({ default: Patch })),
    ),
  },
} satisfies Plugin;
