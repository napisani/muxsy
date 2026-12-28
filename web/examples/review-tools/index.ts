import type { Plugin } from "@muxsy/sdk";
import { AskForTests, Compare, Paths } from "./Review.tsx";

export default {
  sdk: 1,
  id: "example.review-tools",
  view: { title: "Compare files", render: Compare },
  selection: AskForTests,
  replace: { "muxsy.changes/tree": Paths },
} satisfies Plugin;
