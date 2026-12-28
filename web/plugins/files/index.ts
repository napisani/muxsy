import { lazy } from "react";
import type { Plugin } from "@muxsy/sdk";

export default {
  id: "muxsy.files",
  sdk: 1,
  view: {
    title: "Files",
    help: "Browse or search the live worktree. Ctrl/⌘+P finds a file.",
    render: lazy(() =>
      import("./Files.tsx").then(({ Files }) => ({ default: Files })),
    ),
  },
  parts: {
    "muxsy.files/explorer": lazy(() =>
      import("./Explorer.tsx").then(({ Explorer }) => ({ default: Explorer })),
    ),
    "muxsy.files/reader": lazy(() =>
      import("./SourceFile.tsx").then(({ SourceFile }) => ({
        default: SourceFile,
      })),
    ),
  },
} satisfies Plugin;
