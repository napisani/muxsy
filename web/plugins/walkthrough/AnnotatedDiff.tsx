import {
  Delta,
  sessionKey,
  sourceHref,
  sourceStyles,
  useFileReading,
  usePageKeys,
  type FileChange,
  type ViewProps,
} from "@muxsy/sdk";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import styles from "./annotated.module.css";
import { Diagrams, type Follow } from "./Diagram.tsx";
import { NotedLines, type Mark } from "./NotedLines.tsx";
import { Shell, type BodyProps } from "./Shell.tsx";
import shell from "./shell.module.css";
import { Check, Overview, ReviewedButton } from "./StepText.tsx";
import { locate, type Note, type Step } from "./walkthrough.ts";

type Stop = { step: Step; number: number; note: Note; at: number };

function NoteCard({
  stop: { step, number, note, at },
  active,
  stale,
  steps,
  follow,
}: {
  stop: Stop;
  steps: number;
  active: boolean;
  stale?: boolean;
  follow: Follow;
}) {
  const visuals = step.visuals ?? [];
  const [choice, choose] = useState<boolean>();
  const open = choice ?? (active && at === 0);

  return (
    <aside
      className={styles.card}
      data-active={active}
      data-card={`${number}.${at}`}
      aria-label={`Note, step ${number}`}
    >
      <strong>
        {number}. {step.title}
      </strong>
      {at === 0 ? <p className={shell.prose}>{step.why}</p> : null}
      <p className={shell.prose}>{note.text}</p>
      {at === 0 ? <Check step={step} /> : null}
      {stale ? (
        <p className={shell.stale}>
          These lines are not in the diff. They may have changed since the note
          was written.
        </p>
      ) : null}
      {visuals.length ? (
        <button
          type="button"
          className={styles.fold}
          aria-expanded={open}
          onClick={() => choose(!open)}
        >
          {open ? "Hide diagram" : "Show diagram"}
        </button>
      ) : null}
      {open ? (
        <Diagrams visuals={visuals} steps={steps} follow={follow} />
      ) : null}
    </aside>
  );
}

type FileProps = Pick<
  BodyProps,
  "review" | "split" | "jumps" | "go" | "showFile"
> & { file: FileChange; stops: readonly Stop[]; active?: Stop };

function NotedFile({
  review,
  file,
  stops,
  active,
  split,
  jumps,
  go,
  showFile,
}: FileProps) {
  const { session, pane, base, target } = review;
  const scroll = useRef<HTMLDivElement>(null);

  const { shown, status } = useFileReading({
    session,
    pane,
    handle: base.review.handle,
    file,
    checkout: { root: base.root, reviewKey: base.review.key },
    visible: true,
  });

  const places = useMemo(
    () =>
      stops.map((stop) => ({ stop, place: locate(shown.hunks, stop.note) })),
    [stops, shown],
  );

  const card = active ? `${active.number}.${active.at}` : undefined;
  const loaded = status === undefined;

  useLayoutEffect(() => {
    const target = card
      ? scroll.current?.querySelector(`[data-card="${card}"]`)
      : undefined;

    if (target) {
      target.scrollIntoView({ block: "center" });
    } else {
      scroll.current?.scrollTo({ top: 0 });
    }
  }, [card, jumps, loaded]);

  const draw = (stop: Stop, stale?: boolean) => (
    <NoteCard
      key={`${stop.number}.${stop.at}`}
      stop={stop}
      active={stop === active}
      stale={stale}
      steps={review.tour.steps.length}
      follow={{
        path: (path) => showFile(path, stop.number),
        step: (step) => go({ step, note: 0 }),
      }}
    />
  );

  const marks = places.flatMap(({ stop, place }): Mark[] =>
    place ? [{ ...place, card: draw(stop) }] : [],
  );

  const lost = loaded ? places.filter(({ place }) => !place) : [];

  return (
    <>
      <header className={sourceStyles.fileHead}>
        <h2 className={sourceStyles.path}>
          {file.previous_path ? (
            <span className={sourceStyles.previousPath}>
              {file.previous_path} →{" "}
            </span>
          ) : null}
          {file.path}
        </h2>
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
      <div
        ref={scroll}
        className={styles.scroll}
        tabIndex={0}
        role="region"
        aria-label="Annotated diff"
      >
        {lost.map(({ stop }) => draw(stop, true))}
        {status ? (
          <p className={sourceStyles.note} role="status">
            {status}
          </p>
        ) : null}
        {loaded && !shown.hunks.length ? (
          <p className={sourceStyles.note}>
            {shown.problem ?? "No text changes to display."}
          </p>
        ) : null}
        <NotedLines
          review={review}
          file={shown}
          sections={shown.hunks}
          marks={marks}
          split={split}
        />
      </div>
    </>
  );
}

function Body({
  review,
  hidden,
  split,
  done,
  spot,
  jumps,
  go,
  toggleDone,
  showFile,
}: BodyProps) {
  const { tour } = review;

  const stops = useMemo(
    () =>
      tour.steps.flatMap((step, index) =>
        step.notes.map((note, at): Stop => ({
          step,
          number: index + 1,
          note,
          at,
        })),
      ),
    [tour.steps],
  );

  const route = stops.filter(({ note }) => !hidden.has(note.path));

  const current = stops.find(
    ({ number, at }) => number === spot.step && at === spot.note,
  );

  const position = current ? route.indexOf(current) : -1;
  const path = spot.path ?? current?.note.path;
  const file = review.files.find((entry) => entry.path === path);

  const own = useMemo(
    () => stops.filter(({ note }) => note.path === path),
    [stops, path],
  );

  const aside = spot.path !== undefined;
  const next = route[position + 1];

  function visit(stop: Stop | undefined) {
    go(stop ? { step: stop.number, note: stop.at } : { step: 0, note: 0 });
  }

  usePageKeys((event) => {
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return;
    }

    if (event.key === "n" && next) {
      visit(next);
    } else if (event.key === "p" && current) {
      visit(route[position - 1]);
    }
  });

  const follow = {
    path: showFile,
    step: (step: number) => go({ step, note: 0 }),
  };

  let page = (
    <div className={styles.overview}>
      <Overview review={review} current={spot.step} follow={follow} />
    </div>
  );

  if (file) {
    page = (
      <NotedFile
        key={file.path}
        review={review}
        file={file}
        stops={own}
        active={aside ? undefined : current}
        split={split}
        jumps={jumps}
        go={go}
        showFile={showFile}
      />
    );
  } else if (current) {
    page = (
      <div className={styles.overview}>
        <NoteCard
          stop={current}
          active
          steps={tour.steps.length}
          follow={follow}
        />
        <p className={shell.stale}>
          {current.note.path} is no longer part of these changes.
        </p>
      </div>
    );
  }

  return (
    <>
      {page}
      <footer className={styles.bar}>
        <p>
          {current && !aside ? (
            <>
              <small>
                {position < 0
                  ? "Hidden by your file filters"
                  : `Note ${position + 1} of ${route.length}`}
              </small>
              <br />
              {current.number}. {current.step.title}
            </>
          ) : (
            <small>
              {route.length} notes in {tour.steps.length} steps
            </small>
          )}
        </p>
        {aside ? (
          <button
            type="button"
            className={`${shell.button} ${shell.go}`}
            onClick={() => visit(current)}
          >
            {current ? "Back to the walkthrough" : "Back to the overview"}
          </button>
        ) : (
          <>
            {current ? (
              <ReviewedButton
                done={done.includes(current.number)}
                onToggle={() => toggleDone(current.number)}
              />
            ) : null}
            <button
              type="button"
              className={shell.button}
              title="P"
              disabled={!current}
              onClick={() => visit(route[position - 1])}
            >
              Previous
            </button>
            <button
              type="button"
              className={`${shell.button} ${shell.go}`}
              title="N"
              disabled={!next}
              onClick={() => visit(next)}
            >
              {current ? "Next note" : "Start"}
            </button>
          </>
        )}
      </footer>
    </>
  );
}

export function AnnotatedDiff(view: ViewProps) {
  return (
    <Shell
      key={sessionKey(view.session)}
      view={view}
      sibling={{ id: "muxsy.guide", title: "Guide" }}
      showsAnyFile
      Body={Body}
    />
  );
}
