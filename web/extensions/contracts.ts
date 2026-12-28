import type { ComponentType } from "react";
import type { Comparison, FilePage, Session } from "../api/contracts.ts";
import type { Route, SourceTarget } from "../app/route-fragment.ts";
import type {
  DiffAnchor,
  FileAnchor,
} from "../components/Annotations/annotation.ts";
import type { FileChange, Viewed } from "../model/source/changeModel.ts";
import type { Checkout } from "../hooks/source/useFiles.ts";
import type { FileReading } from "../hooks/source/useFileReading.ts";
import type { Checkout as DiffCheckout } from "../model/source/diffAnchor.ts";

export type ViewProps = {
  target: SourceTarget & { comparison: Comparison };
  session: Session;
  address?: string;
  back: string;
  route: Pick<Route, "path" | "line">;
  /** Whether the view has room for a list beside two columns of code. */
  wide: boolean;
  filesHref?: string;
};

export type SelectionProps = {
  selection: FileAnchor | DiffAnchor;
  addNote: (body: string) => void;
};

export type TreeProps = {
  files: readonly FileChange[];
  active?: string;
  flat: boolean;
  viewed: Viewed;
  notes: ReadonlyMap<string, number>;
  onPick: (path: string) => void;
};

export type ExplorerProps = {
  source: Checkout;
  root: FilePage;
  active?: string;
  pick: (path: string) => void;
  notes: ReadonlyMap<string, number>;
};

export type FileReaderProps = {
  jump?: FileAnchor;
  source: Checkout;
  path: string;
  target: SourceTarget;
  line?: number;
  revision: number;
  positions: Map<string, { page: number; top: number }>;
};

export type DiffReaderProps = {
  jump?: DiffAnchor;
  reading: FileReading;
  split: boolean;
  wrap: boolean;
  embedded: boolean;
  showTools: boolean;
  annotating: boolean;
  positions: Map<string, number>;
  checkout: DiffCheckout;
  edge?: { edge: "first" | "last"; serial: number };
  onHunkBoundary: (direction: 1 | -1) => void;
  onMoveFile: (direction: 1 | -1) => void;
};

export type Parts = {
  "muxsy.changes/tree": TreeProps;
  "muxsy.changes/reader": DiffReaderProps;
  "muxsy.files/explorer": ExplorerProps;
  "muxsy.files/reader": FileReaderProps;
};

export type Replacement<P> = ComponentType<P & { Original: ComponentType<P> }>;

export type Plugin = {
  id: string;
  sdk: number;
  view?: { title: string; render: ComponentType<ViewProps>; help?: string };
  replaceView?: { id: string; render: Replacement<ViewProps> };
  parts?: { [K in keyof Parts]?: ComponentType<Parts[K]> };
  replace?: { [K in keyof Parts]?: Replacement<Parts[K]> };
  selection?: ComponentType<SelectionProps>;
  action?: ComponentType<{ target: SourceTarget; at: "agent" | "session" }>;
};
