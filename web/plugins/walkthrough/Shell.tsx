import {
  FileSplit,
  TABLET,
  describeFile,
  emptyFilters,
  matchingFiles,
  sourceHref,
  sourceStyles,
  useChanges,
  useChosenWidget,
  useMediaQuery,
  useNoteCounts,
  useSourcePanel,
  useWidgets,
  viewHref,
  type FileChange,
  type ViewProps,
  type Viewed,
  type Widget,
} from "@muxsy/sdk";
import { Result, Schema } from "effect";
import { useMemo, useState, type ComponentType, type ReactNode } from "react";
import type { Review } from "./NotedLines.tsx";
import { Sidebar } from "./Sidebar.tsx";
import { AskAgain, AskForm } from "./AskForm.tsx";
import styles from "./shell.module.css";
import { useProgress, type Progress } from "./useProgress.ts";
import { Walkthrough, stepsOn } from "./walkthrough.ts";

export type Spot = Pick<Progress, "step" | "note"> & { path?: string };

export type BodyProps = {
  review: Review;
  files: readonly FileChange[];
  /** Changed files the filters leave out. A note on a file that left the changes is still shown. */
  hidden: ReadonlySet<string>;
  split: boolean;
  done: readonly number[];
  spot: Spot;
  /** Rises each time the reader asks to go somewhere, so a view scrolls only then. */
  jumps: number;
  go: (spot: Spot) => void;
  /** Records the step scrolled to, without moving. */
  track: (step: number) => void;
  toggleDone: (step: number) => void;
  /** Shows a file's code, preferring a note in the given step. */
  showFile: (path: string, step?: number) => void;
};

type ShellProps = {
  view: ViewProps;
  sibling: { id: string; title: string };
  /** Whether Body can show a file no step covers; otherwise it opens in Changes. */
  showsAnyFile: boolean;
  Body: ComponentType<BodyProps>;
};

const isWalkthrough = Schema.is(
  Schema.Struct({ kind: Schema.Literal("walkthrough") }),
);

const decode = Schema.decodeUnknownResult(Walkthrough, { errors: "all" });

function Message({ children }: { children: ReactNode }) {
  return (
    <p className={sourceStyles.note} role="status">
      {children}
    </p>
  );
}

function reviewedFiles(
  tour: Walkthrough,
  files: readonly FileChange[],
  done: readonly number[],
): Viewed {
  return new Map(
    files.flatMap((file) => {
      const steps = stepsOn(tour.steps, file.path);

      return steps.length && steps.every((step) => done.includes(step))
        ? [[file.path, file.fingerprint] as const]
        : [];
    }),
  );
}

function Reading({
  view,
  sibling,
  showsAnyFile,
  Body,
  review,
  id,
  picker,
  refresh,
}: ShellProps & {
  review: Review;
  id: string;
  picker: ReactNode;
  refresh: ReactNode;
}) {
  const { tour, target } = review;
  const compact = !useMediaQuery(TABLET);
  const [progress, update] = useProgress(id);
  const [path, setPath] = useState<string>();
  const [jumps, setJumps] = useState(0);
  const [filters, setFilters] = useState(emptyFilters);
  const [split, setSplit] = useState(true);
  const [sidebar, setSidebar] = useState(true);
  const [compactSidebar, setCompactSidebar] = useState(false);
  const open = compact ? compactSidebar : sidebar;
  const drafts = useNoteCounts(view.address, "diff", review.base.review.key);

  const viewed = useMemo(
    () => reviewedFiles(tour, review.files, progress.done),
    [tour, review.files, progress.done],
  );

  const files = useMemo(
    () => matchingFiles(review.files, filters, viewed),
    [review.files, filters, viewed],
  );

  const hidden = useMemo(() => {
    const shown = new Set(files);

    return new Set(
      review.files.filter((file) => !shown.has(file)).map(({ path }) => path),
    );
  }, [review.files, files]);

  const canSplit = view.wide;
  const step = Math.min(progress.step, tour.steps.length);

  const panel = useSourcePanel(undefined, {
    files: open,
    diff: canSplit && split ? "split" : "unified",
    visibleFiles: files.length,
    totalFiles: review.files.length,
    comparison: tour.comparison,
    loading: "ready",
  });

  function go(spot: Spot) {
    update({ step: spot.step, note: spot.note });
    setPath(spot.path);
    setJumps(jumps + 1);
    setCompactSidebar(false);
  }

  function goToStep(next: number) {
    const shown =
      tour.steps[next - 1]?.notes.findIndex(({ path }) => !hidden.has(path)) ??
      0;

    go({ step: next, note: Math.max(0, shown) });
  }

  function showFile(wanted: string, from = 0) {
    const steps = stepsOn(tour.steps, wanted);
    const next = steps.includes(from) ? from : steps[0];

    if (next) {
      go({
        step: next,
        note:
          tour.steps[next - 1]?.notes.findIndex(
            (note) => note.path === wanted,
          ) ?? 0,
      });
    } else if (showsAnyFile) {
      go({ step, note: progress.note, path: wanted });
    } else {
      location.hash = sourceHref("changes", target, wanted);
    }
  }

  return (
    <div
      {...panel.root}
      className={`${sourceStyles.review} ${styles.shell}`}
      data-files={open}
    >
      <header className={sourceStyles.toolbar}>
        <button
          type="button"
          aria-controls={panel.list.id}
          aria-expanded={compact ? open : undefined}
          aria-pressed={compact ? undefined : open}
          onClick={() =>
            compact ? setCompactSidebar(!open) : setSidebar(!open)
          }
        >
          {compact && open ? "Back to reading" : "Steps and files"}
        </button>
        {picker}
        <span className={styles.count} role="status">
          {progress.done.length} of {tour.steps.length} reviewed
        </span>
        {canSplit ? (
          <button
            type="button"
            aria-pressed={split}
            onClick={() => setSplit(!split)}
          >
            Side by side
          </button>
        ) : null}
        {refresh}
        <a
          className={sourceStyles.button}
          href={viewHref(sibling.id, view.target)}
        >
          {sibling.title}
        </a>
      </header>
      <div className={sourceStyles.workspace}>
        <FileSplit
          label="Steps and files"
          list={panel.list}
          active={!compact && open}
          wide={canSplit}
          files={
            <Sidebar
              tour={tour}
              files={files}
              total={review.files}
              active={
                showsAnyFile
                  ? (path ?? tour.steps[step - 1]?.notes[progress.note]?.path)
                  : undefined
              }
              viewed={viewed}
              notes={drafts}
              filters={filters}
              onFilter={setFilters}
              hidden={hidden}
              step={step}
              done={progress.done}
              onStep={goToStep}
              onPick={(wanted) =>
                showsAnyFile
                  ? go({ step, note: progress.note, path: wanted })
                  : showFile(wanted)
              }
            />
          }
        >
          <div className={sourceStyles.reader}>
            <Body
              review={review}
              files={files}
              hidden={hidden}
              split={canSplit && split}
              done={progress.done}
              spot={{ step, note: progress.note, path }}
              jumps={jumps}
              go={go}
              track={(next) => update({ step: next, note: 0 })}
              showFile={showFile}
              toggleDone={(next) =>
                update({
                  done: progress.done.includes(next)
                    ? progress.done.filter((entry) => entry !== next)
                    : [...progress.done, next],
                })
              }
            />
          </div>
        </FileSplit>
      </div>
    </div>
  );
}

function Opened({
  widget,
  tour,
  picker,
  ...props
}: ShellProps & { widget: Widget; tour: Walkthrough; picker: ReactNode }) {
  const { session, target } = props.view;
  const [revision, setRevision] = useState(0);

  const load = useChanges({
    session,
    pane: widget.pane,
    comparison: tour.comparison,
    revision,
  });

  const base = load.kind === "ready" ? load.data : undefined;

  const files = useMemo(
    () =>
      base?.files
        .map(describeFile)
        .toSorted((left, right) => left.path.localeCompare(right.path)),
    [base],
  );

  const refresh = (
    <button
      type="button"
      disabled={load.kind === "ready" && load.refreshing}
      onClick={() => setRevision(revision + 1)}
    >
      Refresh
    </button>
  );

  if (base && files) {
    const review = {
      tour,
      session,
      base,
      files,
      pane: widget.pane,
      target: { ...target, pane: widget.pane, comparison: tour.comparison },
    };

    return (
      <Reading
        {...props}
        review={review}
        id={`${widget.id}:${widget.revision}`}
        picker={picker}
        refresh={refresh}
      />
    );
  }

  return (
    <div className={styles.empty}>
      <div className={sourceStyles.toolbar}>{picker}</div>
      <Message>
        {load.kind === "failed"
          ? `Could not read the changes: ${load.problem}`
          : "Reading changes…"}
      </Message>
      {load.kind === "failed" ? (
        <div className={sourceStyles.toolbar}>{refresh}</div>
      ) : null}
    </div>
  );
}

/** Finds the Session's walkthroughs, reads the changes they describe and lays out the parts both views share. */
export function Shell(props: ShellProps) {
  const { session } = props.view;
  const { items, problem } = useWidgets(session);

  const tours = useMemo(
    () => items?.filter(({ data }) => isWalkthrough(data)),
    [items],
  );

  const { current: widget, choose } = useChosenWidget(
    session,
    "walkthrough",
    tours,
  );

  const read = useMemo(() => widget && decode(widget.data), [widget]);

  if (!widget || !read) {
    return (
      <div className={styles.empty}>
        {problem || !tours ? (
          <Message>{problem || "Reading walkthroughs…"}</Message>
        ) : (
          <>
            <h2>No walkthrough yet</h2>
            <p>
              The agent in this pane explains its changes step by step. The
              walkthrough appears here when it is ready.
            </p>
            <AskForm target={props.view.target} />
          </>
        )}
      </div>
    );
  }

  const picker = (
    <>
      {tours && tours.length > 1 ? (
        <select
          aria-label="Walkthrough"
          value={widget.id}
          onChange={(event) => choose(event.target.value)}
        >
          {tours.map(({ id, title }) => (
            <option key={id} value={id}>
              {title}
            </option>
          ))}
        </select>
      ) : null}
      {problem ? (
        <span className={sourceStyles.problem} role="status">
          Not updating: {problem}
        </span>
      ) : null}
      <AskAgain target={props.view.target} />
    </>
  );

  if (Result.isFailure(read)) {
    return (
      <div className={styles.empty}>
        <div className={sourceStyles.toolbar}>{picker}</div>
        <h2>{widget.title} cannot be shown</h2>
        <p>Ask the agent to fix the data of widget {widget.id}:</p>
        <pre className={styles.problem}>{read.failure.message}</pre>
      </div>
    );
  }

  return (
    <Opened
      key={`${widget.id}:${widget.revision}`}
      {...props}
      widget={widget}
      tour={read.success}
      picker={picker}
    />
  );
}
