import { lazy } from "react";
import type { Plugin } from "@muxsy/sdk";

export const guide = {
  id: "muxsy.guide",
  sdk: 1,
  view: {
    title: "Guide",
    help: "Read the agent's walkthrough of these changes step by step. N and P move between steps.",
    render: lazy(() =>
      import("./Guide.tsx").then(({ Guide }) => ({ default: Guide })),
    ),
  },
} satisfies Plugin;

export const annotatedDiff = {
  id: "muxsy.annotated-diff",
  sdk: 1,
  view: {
    title: "Annotated diff",
    help: "Read the agent's walkthrough as notes on the diff. N and P move between notes.",
    render: lazy(() =>
      import("./AnnotatedDiff.tsx").then(({ AnnotatedDiff }) => ({
        default: AnnotatedDiff,
      })),
    ),
  },
} satisfies Plugin;
