import { useAnnotationDrafts } from "../components/Annotations/draftContext.ts";

export type * from "./contracts.ts";

export { usePluginBackend } from "./backend.ts";

// Plugins run with the page's authority (ADR 0041): they get its live state,
// its daemon connection with every method and decoder, and its unsent messages.
export {
  useDaemon,
  useDaemonStore,
  type WebDaemon,
} from "../hooks/useDaemon.ts";

export * from "../api/contracts.ts";

export {
  emptyDraft,
  useAnnotationDrafts,
} from "../components/Annotations/draftContext.ts";

export { deliveryBusy, type Delivery } from "../model/delivery-state.ts";

export { useQueue } from "../components/Queue/useQueue.ts";

export { resolveSource } from "../app/sourceTarget.ts";

export { PartMount, ViewMount } from "./Mount.tsx";

export { useViewAvailable } from "./registry.ts";

export {
  sourceHref,
  viewHref,
  type SourceTarget,
} from "../app/route-fragment.ts";

export { FeedbackButton, FeedbackDetails } from "../app/Feedback/Feedback.tsx";

export { HelpButton } from "../app/HelpButton.tsx";

export {
  sideName,
  type Anchor,
  type FileAnchor,
  type DiffAnchor,
} from "../components/Annotations/annotation.ts";

export { useAnnotationTools } from "../components/Annotations/annotationTools.ts";

export {
  Row,
  type Gutters,
  type Markup,
} from "../components/Source/CodeLines.tsx";

export { DiffRows } from "../components/Source/DiffRows.tsx";

export { default as sourceStyles } from "../components/Source/Source.module.css";

export {
  useCodeMarkup,
  useLineSelection,
} from "../components/Source/useCodeLines.tsx";

export { useSourcePanel } from "../components/Source/useSourcePanel.ts";

export { rowEvents } from "../components/Source/rowEvents.ts";

export { FilePicker } from "../components/Source/FilePicker.tsx";

export { Delta, FileRow } from "../components/Source/FileRow.tsx";

export {
  GlobFilter,
  KindFilters,
  NameFilter,
} from "../components/Source/FileFilters.tsx";

export { FilterGroup } from "../components/Source/FilterGroup.tsx";

export { FileSplit } from "../components/Source/FileSplit.tsx";

export { mountEffect, useRunEffect } from "../hooks/effectTasks.ts";

export {
  useSessionChoice,
  useSessionSwitch,
} from "../hooks/useSessionLayout.ts";

export { useNear } from "../hooks/useNear.ts";

export { usePageKeys } from "../hooks/usePageKeys.ts";

export { useWidgets } from "./Widgets/useWidgets.ts";

export { useChosenWidget } from "./Widgets/useChosenWidget.ts";

export { DESKTOP, TABLET, useMediaQuery } from "../hooks/useWide.ts";

export {
  useChanges,
  type ChangesSource,
  type Load,
} from "../hooks/source/useChanges.ts";

export {
  useFileReading,
  type FileReading,
} from "../hooks/source/useFileReading.ts";

export {
  useRoot,
  useKindCounts,
  useFindPaths,
  useDirectory,
  useFile,
  useSearch,
  type Checkout,
} from "../hooks/source/useFiles.ts";

export * from "../model/present.ts";

export {
  changeKinds,
  describeFile,
  emptyFilters,
  fileKind,
  fileKinds,
  fileTree,
  isViewed,
  matchingFiles,
  type FileChange,
  type FileKind,
  type Filters,
  type Folder,
  type Hunk,
  type Line,
  type Viewed,
} from "../model/source/changeModel.ts";

export {
  anchorDiff,
  includesLine,
  lineNumber,
  type Checkout as DiffCheckout,
  type LinePoint,
} from "../model/source/diffAnchor.ts";

export {
  noteLines,
  type DiffPlace,
  type LineNotes,
} from "../model/source/diffNotes.ts";

export {
  contextGap,
  editedWords,
  hunkStops,
  pairLines,
  wordEdits,
  type PairedLine,
  type Span,
} from "../model/source/diffRead.ts";

export { fileKeys, fuzzy } from "../model/source/fileNavigation.ts";

export { parseGlobs } from "../model/source/pathGlob.ts";

export function useNoteCounts(
  address: string | undefined,
  kind: "file" | "diff",
  key?: string,
) {
  const { drafts } = useAnnotationDrafts();
  const notes = new Map<string, number>();

  for (const { anchor } of address
    ? (drafts.get(address)?.annotations ?? [])
    : []) {
    if (
      anchor.kind === kind &&
      (anchor.kind === "file" ? anchor.checkout : anchor.reviewKey) === key
    ) {
      notes.set(anchor.path, (notes.get(anchor.path) ?? 0) + 1);
    }
  }

  return notes;
}
