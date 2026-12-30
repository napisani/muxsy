import {
  Delta,
  FileSplit,
  TABLET,
  emptyFilters,
  matchingFiles,
  sessionKey,
  sourceHref,
  sourceStyles,
  useFileReading,
  useMediaQuery,
  useNear,
  useNoteCounts,
  usePageKeys,
  useSourcePanel,
  viewHref,
  type FileChange,
  type ViewProps,
  type Viewed,
} from "@muxsy/sdk";
import {
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Diagrams } from "./Diagram.tsx";
import styles from "./guide.module.css";
import { NotedLines, type Review } from "./NotedLines.tsx";
import { Shell, type BodyProps } from "./Shell.tsx";
import shell from "./shell.module.css";
import { Sidebar } from "./Sidebar.tsx";
import { Check, Overview, ReviewedButton } from "./StepText.tsx";
import { useProgress, type Progress } from "./useProgress.ts";
import {
  locate,
  stepsOn,
  uncovered,
  type Note,
  type Walkthrough,
} from "./walkthrough.ts";

const context = 4;

type Spot = Pick<Progress, "step" | "note">;

function Excerpt({
  review,
  file,
  note,
  split,
}: {
  review: Review;
  file: FileChange;
  note: Note;
  split: boolean;
}) {
  const { session, pane, base, target } = review;
  const ref = useRef<HTMLElement>(null);

  const { shown, status } = useFileReading({
    session,
    pane,
    handle: base.review.handle,
    file,
    checkout: { root: base.root, reviewKey: base.review.key },
    visible: useNear(ref),
  });

  const part = useMemo(() => {
    const place = locate(shown.hunks, note);
    const lines = place && shown.hunks[place.hunk]?.lines;

    if (!lines) {
      return undefined;
    }

    const from = Math.max(0, place.first - context);

    return {
      hunks: [{ lines: lines.slice(from, place.last + context + 1) }],
      place: {
        ...place,
        hunk: 0,
        first: place.first - from,
        last: place.last - from,
      },
    };
  }, [shown, note]);

  return (
    <article ref={ref} className={styles.excerpt} aria-label={file.path}>
      <header className={sourceStyles.fileHead}>
        <h3 className={sourceStyles.path}>{file.path}</h3>
        {shown.deferred ? null : (
          <Delta adds={shown.adds} deletes={shown.deletes} />
        )}
        <a
          className={sourceStyles.button}
          href={sourceHref("changes", target, file.path)}
        >
          Open in Changes
        </a>
      </header>
      {part ? (
        <NotedLines review={review} file={shown} {...part} split={split} />
      ) : (
        <p className={sourceStyles.note} role="status">
          {status ??
            "These lines are not in the diff. They may have changed since the note was written."}
        </p>
      )}
    </article>
  );
}

type StepsProps = {
  review: Review;
  files: readonly FileChange[];
  /** Changed files the filters leave out. A note on a file that left the changes is still shown. */
  hidden: ReadonlySet<string>;
  split: boolean;
  done: readonly number[];
  spot: Spot;
  /** Rises each time the reader asks to go somewhere, so the page scrolls only then. */
  jumps: number;
  go: (spot: Spot) => void;
  /** Records the step scrolled to, without moving. */
  track: (step: number) => void;
  toggleDone: (step: number) => void;
  /** Shows a file's code, preferring a note in the given step. */
  showFile: (path: string, step?: number) => void;
};

function Steps({
  review,
  files,
  hidden,
  split,
  done,
  spot,
  jumps,
  go,
  track,
  toggleDone,
  showFile,
}: StepsProps) {
  const { tour } = review;
  const pane = useRef<HTMLDivElement>(null);
  // Scrolling to a short last step cannot bring it to the top, so only the reader's own scrolling changes the step.
  const reading = useRef(false);
  const shown = new Map(files.map((file) => [file.path, file]));
  const { step, note } = spot;

  const showSpot = useEffectEvent(() => {
    reading.current = false;
    const section = pane.current?.querySelector(`[data-step="${step}"]`);

    (note
      ? section?.querySelector(`[data-note="${note}"]`)
      : section
    )?.scrollIntoView({ block: "start" });
  });

  useLayoutEffect(() => {
    showSpot();
  }, [jumps]);

  usePageKeys((event) => {
    if (
      event.metaKey ||
      event.ctrlKey ||
      event.altKey ||
      (event.key !== "n" && event.key !== "p")
    ) {
      return;
    }

    go({
      step: Math.min(
        Math.max(step + (event.key === "n" ? 1 : -1), 0),
        tour.steps.length,
      ),
      note: 0,
    });
  });

  function follow() {
    const top = pane.current?.getBoundingClientRect().top ?? 0;

    const sections = [
      ...(pane.current?.querySelectorAll<HTMLElement>("[data-step]") ?? []),
    ];

    const current = Number(
      sections.findLast(
        (section) => section.getBoundingClientRect().top <= top + 96,
      )?.dataset.step ?? 0,
    );

    if (reading.current && current !== step) {
      track(current);
    }
  }

  const read = () => {
    reading.current = true;
  };

  const hiddenSteps = tour.steps.filter(({ notes }) =>
    notes.every(({ path }) => hidden.has(path)),
  ).length;

  const missed = uncovered(tour, files);

  return (
    <div
      ref={pane}
      className={styles.pane}
      tabIndex={0}
      role="region"
      aria-label="Guide"
      onScroll={follow}
      onWheel={read}
      onTouchMove={read}
      onPointerDown={read}
      onKeyDown={read}
    >
      <div className={styles.document}>
        <section data-step={0}>
          <Overview
            review={review}
            current={0}
            follow={{
              path: showFile,
              step: (next) => go({ step: next, note: 0 }),
            }}
          />
        </section>
        {hiddenSteps ? (
          <p className={shell.stale} role="status">
            {hiddenSteps} {hiddenSteps === 1 ? "step is" : "steps are"} hidden
            by your file filters.
          </p>
        ) : null}
        {tour.steps.map((entry, index) => {
          const number = index + 1;

          const notes = entry.notes
            .map((item, at) => ({ item, at }))
            .filter(({ item }) => !hidden.has(item.path));

          return notes.length ? (
            <section key={number} data-step={number}>
              <div className={shell.head}>
                <span
                  className={shell.number}
                  data-done={done.includes(number)}
                >
                  {number}
                </span>
                <h2>{entry.title}</h2>
                <ReviewedButton
                  done={done.includes(number)}
                  onToggle={() => toggleDone(number)}
                />
              </div>
              <p className={shell.prose}>{entry.why}</p>
              <Check step={entry} />
              <Diagrams
                visuals={entry.visuals ?? []}
                steps={tour.steps.length}
                follow={{
                  path: (path) => showFile(path, number),
                  step: (next) => go({ step: next, note: 0 }),
                }}
              />
              {notes.map(({ item, at }) => {
                const file = shown.get(item.path);

                return (
                  <div key={at} className={styles.noteBlock} data-note={at}>
                    <p className={shell.prose}>{item.text}</p>
                    {file ? (
                      <Excerpt
                        review={review}
                        file={file}
                        note={item}
                        split={split}
                      />
                    ) : (
                      <p className={shell.stale}>
                        {item.path} is no longer part of these changes.
                      </p>
                    )}
                  </div>
                );
              })}
            </section>
          ) : null;
        })}
        {missed.length ? (
          <section>
            <div className={shell.head}>
              <h2>Not in the walkthrough</h2>
            </div>
            <p className={shell.prose}>
              No step covers{" "}
              {missed.length === 1
                ? "this file"
                : `these ${missed.length} files`}
              .
            </p>
            <ul className={styles.missed}>
              {missed.map((file) => (
                <li key={file.path}>
                  <a href={sourceHref("changes", review.target, file.path)}>
                    {file.path}
                  </a>{" "}
                  {file.deferred ? null : (
                    <Delta adds={file.adds} deletes={file.deletes} />
                  )}
                </li>
              ))}
            </ul>
          </section>
        ) : null}
      </div>
    </div>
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

function Body({ view, review, id, picker, refresh }: BodyProps) {
  const { tour, target } = review;
  const compact = !useMediaQuery(TABLET);
  const [progress, update] = useProgress(id);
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
          href={viewHref("muxsy.annotated-diff", view.target)}
        >
          Annotated diff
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
              viewed={viewed}
              notes={drafts}
              filters={filters}
              onFilter={setFilters}
              hidden={hidden}
              step={step}
              done={progress.done}
              onStep={goToStep}
              onPick={(wanted) => showFile(wanted)}
            />
          }
        >
          <div className={sourceStyles.reader}>
            <Steps
              review={review}
              files={files}
              hidden={hidden}
              split={canSplit && split}
              done={progress.done}
              spot={{ step, note: progress.note }}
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

export function Guide(view: ViewProps) {
  return <Shell key={sessionKey(view.session)} view={view} Body={Body} />;
}
