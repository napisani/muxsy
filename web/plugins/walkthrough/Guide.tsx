import {
  Delta,
  sessionKey,
  sourceHref,
  sourceStyles,
  useFileReading,
  useNear,
  usePageKeys,
  type FileChange,
  type ViewProps,
} from "@muxsy/sdk";
import { useEffectEvent, useLayoutEffect, useMemo, useRef } from "react";
import { Diagrams } from "./Diagram.tsx";
import styles from "./guide.module.css";
import { NotedLines, type Review } from "./NotedLines.tsx";
import { Shell, type BodyProps } from "./Shell.tsx";
import shell from "./shell.module.css";
import { Check, Overview, ReviewedButton } from "./StepText.tsx";
import { locate, uncovered, type Note } from "./walkthrough.ts";

const context = 4;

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
      sections: [{ lines: lines.slice(from, place.last + context + 1) }],
      marks: [
        {
          ...place,
          hunk: 0,
          first: place.first - from,
          last: place.last - from,
        },
      ],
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

function Body({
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
}: BodyProps) {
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

export function Guide(view: ViewProps) {
  return (
    <Shell
      key={sessionKey(view.session)}
      view={view}
      sibling={{ id: "muxsy.annotated-diff", title: "Annotated diff" }}
      showsAnyFile={false}
      Body={Body}
    />
  );
}
