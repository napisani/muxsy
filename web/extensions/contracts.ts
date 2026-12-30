import type { Schema } from "effect";
import type { ComponentType, ReactNode } from "react";
import type {
  Agent,
  Comparison,
  FilePage,
  Session,
  SessionChanges,
  Turn,
} from "../api/contracts.ts";
import type { Route, SourceTarget } from "../app/route-fragment.ts";
import type {
  DiffAnchor,
  FileAnchor,
} from "../components/Annotations/annotation.ts";
import type { FileChange, Hunk, Viewed } from "../model/source/changeModel.ts";
import type { DiffPlace } from "../model/source/diffNotes.ts";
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
  tags?: ReadonlyMap<string, FileTag>;
  onPick: (path: string) => void;
};

/** A few characters beside a file in the list, and what they mean. */
export type FileTag = { text: string; label: string };

/** A note drawn in a diff, on the lines it is about. */
export type DiffNote = {
  id: string;
  /** Finds its lines, or nothing once the diff no longer has them. */
  locate: (hunks: readonly Hunk[]) => DiffPlace | undefined;
  /** Drawn under its lines, or ahead of the file's when they are lost. */
  card: (lost: boolean) => ReactNode;
};

/** Where a reader was sent: a note in a file, or the introduction. A new object sends them again. */
export type ReviewSpot = { path?: string; note?: string };

/** What a view that takes the reader through a review in its own order puts around the diffs. */
export type ReviewGuide = {
  /** Names the list. */
  label: string;
  /** Leads the list of files. shown has the paths its filters keep. */
  steps: (shown: ReadonlySet<string>) => ReactNode;
  /** Stays below the diffs, in place of the file navigation. */
  bar: (shown: ReadonlySet<string>) => ReactNode;
  /** Comes ahead of the first file, or alone where one file shows at a time. */
  intro: ReactNode;
  notes: ReadonlyMap<string, readonly DiffNote[]>;
  tags: ReadonlyMap<string, FileTag>;
  /** Undefined while the reader looks at a file of their own choice. */
  spot?: ReviewSpot;
  /** Called when the reader chooses a file. */
  onLeave: () => void;
};

export type ReviewProps = {
  session: Session;
  pane: string;
  /** The agent that gets the annotations. */
  agent?: string;
  base: SessionChanges;
  target: SourceTarget;
  /** Leads the toolbar. */
  heading: ReactNode;
  /** Reads the comparison again. */
  refresh: ReactNode;
  path?: string;
  wide: boolean;
  guide?: ReviewGuide;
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
  /** With notes, even none, hunks that only add take the full width of a split view. */
  notes?: readonly DiffNote[];
  /** The note to scroll to. */
  spot?: ReviewSpot;
  checkout: DiffCheckout;
  edge?: { edge: "first" | "last"; serial: number };
  onHunkBoundary: (direction: 1 | -1) => void;
  onMoveFile: (direction: 1 | -1) => void;
};

export type HostParts = {
  "muxsy.sessions/row": RowBodyProps;
  "muxsy.inbox/row": RowBodyProps;
  "muxsy.session/header": RowProps & {
    name: string;
    address?: string;
    source?: SourceTarget;
    children: ReactNode;
  };
  "muxsy.conversation/header": AnswerProps & { sender?: string; time: string };
  "muxsy.home/header": { pages: readonly { id: string; title: string }[] };
};

export type RowBodyProps = RowProps & {
  name: string;
  selected: boolean;
  href: string;
  age?: string;
  detail?: string;
  icon: ReactNode;
  glyphs: ReactNode;
  after?: ReactNode;
  review?: Session["metadata"]["review"];
};

export type Parts = HostParts & {
  "muxsy.changes/review": ReviewProps;
  "muxsy.changes/tree": TreeProps;
  "muxsy.changes/reader": DiffReaderProps;
  "muxsy.files/explorer": ExplorerProps;
  "muxsy.files/reader": FileReaderProps;
};

/** Under an agent's finished answer in the conversation. */
export type AnswerProps = { turn: Turn; address: string };

/** In place of a fenced code block of one language in an agent's answer. */
export type FenceProps = { language: string; code: string };

/**
 * A tool the agent called, drawn in place of its line among a turn's steps.
 * `input` is the call's arguments, to decode, and `output` what the tool
 * answered. Either may be missing or cut, and not every agent records them.
 */
export type CardProps = {
  call?: string;
  tool: string;
  text: string;
  input?: Schema.Json;
  output?: string;
};

/** A page of the plugin's own, outside any Session. */
export type PageProps = { back: string };

/** After the name of a row in Inbox or Sessions. A session row has no agent. */
export type RowProps = { session?: Session; agent?: Agent };

/** A completion replaces the current @token, never submits the message. */
export type Completion = { name: string; insert: string; description?: string };

/** Controls edit plain text. Offsets are those of the textarea. */
export type ComposerProps = {
  address: string;
  text: string;
  selection: { start: number; end: number; text: string };
  insert: (text: string) => void;
  replaceSelection: (text: string) => void;
  attach: (title: string, body: string) => void;
};

/** Something a person runs from the command palette, or by `key` such as "mod+shift+d". */
export type Command = {
  id: string;
  title: string;
  key?: string;
  run: () => void;
};

export type Replacement<P> = ComponentType<P & { Original: ComponentType<P> }>;

export type Plugin = {
  id: string;
  sdk: 1;
  /** Sample operation results, keyed by operation name. Only for the fixture tab. */
  preview?: Schema.JsonObject;
  view?: { title: string; render: ComponentType<ViewProps>; help?: string };
  replaceView?: { id: string; render: Replacement<ViewProps> };
  parts?: { [K in keyof Parts]?: ComponentType<Parts[K]> };
  replace?: { [K in keyof Parts]?: Replacement<Parts[K]> };
  selection?: ComponentType<SelectionProps>;
  action?: ComponentType<{ target: SourceTarget; at: "agent" | "session" }>;
  answer?: ComponentType<AnswerProps>;
  cards?: { [tool: string]: ComponentType<CardProps> };
  fences?: { [language: string]: ComponentType<FenceProps> };
  page?: { title: string; render: ComponentType<PageProps>; nav?: boolean };
  tile?: ComponentType;
  rowAction?: ComponentType<RowProps>;
  suggestions?: ComponentType<ComposerProps>;
  composerMenu?: ComponentType<ComposerProps>;
  row?: ComponentType<RowProps>;
  composer?: ComponentType<ComposerProps>;
  complete?: (request: {
    address: string;
    query: string;
  }) => readonly Completion[];
  commands?: readonly Command[];
};
