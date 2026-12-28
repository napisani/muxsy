import { useMemo, useState } from "react";
import type { Session } from "../../api/contracts.ts";
import type { DiffAnchor } from "../../components/Annotations/annotation.ts";
import {
  describeFile,
  type FileChange,
} from "../../model/source/changeModel.ts";
import { anchorDiff } from "../../model/source/diffAnchor.ts";
import { useChanges, type Load } from "./useChanges.ts";

/** One file of a review as the reader shows it. */
export type FileReading = {
  /** The comparison's version of the file, once a deferred one has loaded. */
  canonical: FileChange;
  /** What to draw: the whole file once a read of it matches canonical, else canonical. */
  shown: FileChange;
  /** Whether shown has every line of the file. */
  complete: boolean;
  /** Why a deferred file cannot be drawn yet; undefined once it can. */
  status?: string;
  /** Why the whole file is not shown after it was asked for. */
  problem?: string;
  loading: boolean;
  /** Asks for the whole file; asking again reads it again. */
  expand: () => void;
};

type ReadingSource = {
  jump?: DiffAnchor;
  session: Session;
  pane: string;
  handle: string;
  file: FileChange;
  checkout: { root: string; reviewKey: string };
  /** False while the file is off screen or collapsed: nothing is read. */
  visible: boolean;
};

function patchIdentity(file: FileChange): string {
  const headers = file.patch.match(
    /^(?:index |old mode |new mode |new file mode |deleted file mode |similarity index ).*$/gm,
  );

  const changed = file.hunks.flatMap(({ lines }) =>
    lines
      .filter(({ kind }) => kind !== "same")
      .map(({ kind, before, after, text }) => [kind, before, after, text]),
  );

  return JSON.stringify([
    file.path,
    file.previous_path,
    file.status,
    headers,
    changed,
  ]);
}

// A whole-file read may only replace the comparison's file when its blobs and
// changed lines are the same; only the context around them may differ.
function sameComparison(preview: FileChange, complete: FileChange): boolean {
  return (
    !complete.deferred &&
    !complete.problem &&
    patchIdentity(preview) === patchIdentity(complete)
  );
}

// An Annotation jump to lines the comparison's excerpt no longer shows needs
// the whole file to find them.
function jumpNeedsContext(
  file: FileChange,
  jump: DiffAnchor | undefined,
  reviewKey: string,
): boolean {
  if (
    !jump ||
    jump.reviewKey !== reviewKey ||
    jump.path !== file.path ||
    file.deferred
  ) {
    return false;
  }

  return !file.hunks.some(
    ({ lines }, hunk) =>
      anchorDiff(
        jump,
        lines,
        { hunk, side: jump.side, number: jump.start },
        { hunk, side: jump.side, number: jump.end },
      )?.excerpt === jump.excerpt,
  );
}

function deferredStatus(preview: Load): string {
  switch (preview.kind) {
    case "failed":
      return `Could not load this file: ${preview.problem}`;
    case "ready":
      return "This file no longer has changes. Refresh the list.";
    default:
      return "Loading this file’s diff…";
  }
}

function contextProblem(
  context: Load,
  complete: FileChange | undefined,
): string | undefined {
  switch (context.kind) {
    case "ready":
      return (
        complete?.problem ??
        "The file no longer matches this comparison. Refresh before opening more context."
      );
    case "failed":
      return context.problem;
    default:
      return undefined;
  }
}

/** Reads one file of a review: its deferred diff, and the whole file when asked for or when an Annotation jump needs it. */
export function useFileReading({
  session,
  pane,
  handle,
  file,
  checkout,
  visible,
  jump,
}: ReadingSource): FileReading {
  const [asked, setAsked] = useState(0);

  const source = { session, pane, handle, path: file.path };

  const preview = useChanges({
    ...source,
    enabled: file.deferred === true && visible,
  });

  const loaded =
    file.deferred && preview.kind === "ready"
      ? preview.data.files.find((entry) => entry.path === file.path)
      : undefined;

  const canonical = useMemo(
    () => (loaded ? describeFile(loaded) : file),
    [file, loaded],
  );

  const wanted =
    visible &&
    !canonical.deferred &&
    (asked > 0 || jumpNeedsContext(canonical, jump, checkout.reviewKey));

  const context = useChanges({
    ...source,
    enabled: wanted,
    fullContext: true,
    revision: asked,
  });

  const read =
    context.kind === "ready" &&
    context.data.full_context &&
    context.data.root === checkout.root
      ? context.data.files.find((entry) => entry.path === file.path)
      : undefined;

  const complete = useMemo(
    () => (read ? describeFile(read) : undefined),
    [read],
  );

  const aligned = useMemo(
    () =>
      complete && sameComparison(canonical, complete) ? complete : undefined,
    [canonical, complete],
  );

  const loading =
    wanted &&
    (context.kind === "pending" ||
      (context.kind === "ready" && Boolean(context.refreshing)));

  return {
    canonical,
    shown: aligned ?? canonical,
    complete: aligned !== undefined,
    loading,
    status: canonical.deferred ? deferredStatus(preview) : undefined,
    problem:
      wanted && !aligned
        ? (contextProblem(context, complete) ??
          (loading ? "Reading more context…" : undefined))
        : undefined,
    expand: () => setAsked((count) => count + 1),
  };
}
