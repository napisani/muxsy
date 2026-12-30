import {
  PartMount,
  sessionKey,
  sourceStyles,
  usePageKeys,
  viewHref,
  type DiffNote,
  type ViewProps,
} from "@muxsy/sdk";
import { useMemo, useState } from "react";
import styles from "./annotated.module.css";
import { Diagrams, type Follow } from "./Diagram.tsx";
import { Shell, type BodyProps } from "./Shell.tsx";
import shell from "./shell.module.css";
import { Steps } from "./Sidebar.tsx";
import { Check, Overview, ReviewedButton } from "./StepText.tsx";
import { useProgress, type Progress } from "./useProgress.ts";
import {
  locate,
  stepTags,
  stepsOn,
  type Note,
  type Step,
  type Walkthrough,
} from "./walkthrough.ts";

type Spot = Pick<Progress, "step" | "note">;

type Stop = { id: string; step: Step; number: number; note: Note; at: number };

const stopId = ({ step, note }: Spot) => `${step}.${note}`;

function stopsOf(tour: Walkthrough): Stop[] {
  return tour.steps.flatMap((step, index) =>
    step.notes.map((note, at) => ({
      id: stopId({ step: index + 1, note: at }),
      step,
      number: index + 1,
      note,
      at,
    })),
  );
}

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

/** Moves through the notes in the order of the walkthrough, past the files the filters hide. */
function NoteBar({
  tour,
  route,
  current,
  away,
  done,
  onVisit,
  onToggleDone,
}: {
  tour: Walkthrough;
  route: readonly Stop[];
  current?: Stop;
  /** Whether the reader left the walkthrough for a file of their own choice. */
  away: boolean;
  done: readonly number[];
  onVisit: (stop: Stop | undefined) => void;
  onToggleDone: (step: number) => void;
}) {
  const position = current ? route.indexOf(current) : -1;
  const next = route[position + 1];

  usePageKeys((event) => {
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return;
    }

    if (event.key === "n" && next) {
      onVisit(next);
    } else if (event.key === "p" && current) {
      onVisit(route[position - 1]);
    }
  });

  return (
    <footer className={styles.bar}>
      <p>
        {current && !away ? (
          <>
            <small>
              Note {position + 1} of {route.length}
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
      {away ? (
        <button
          type="button"
          className={`${shell.button} ${shell.go}`}
          onClick={() => onVisit(current)}
        >
          {current ? "Back to the walkthrough" : "Back to the overview"}
        </button>
      ) : (
        <>
          {current ? (
            <ReviewedButton
              done={done.includes(current.number)}
              onToggle={() => onToggleDone(current.number)}
            />
          ) : null}
          <button
            type="button"
            className={shell.button}
            title="P"
            disabled={!current}
            onClick={() => onVisit(route[position - 1])}
          >
            Previous
          </button>
          <button
            type="button"
            className={`${shell.button} ${shell.go}`}
            title="N"
            disabled={!next}
            onClick={() => onVisit(next)}
          >
            {current ? "Next note" : "Start"}
          </button>
        </>
      )}
    </footer>
  );
}

function Body({ view, review, id, picker, refresh }: BodyProps) {
  const { tour, files } = review;
  const [progress, update] = useProgress(id);
  // Counts the times the reader asked to go somewhere, so that asking again for the same note returns to it.
  const [jumps, setJumps] = useState(0);
  /** The file open in place of a note: one a drawing led to, or by no path one the reader chose. */
  const [away, setAway] = useState<{ path?: string }>();
  const stops = useMemo(() => stopsOf(tour), [tour]);
  const tags = useMemo(() => stepTags(tour, files), [tour, files]);
  const { done } = progress;

  const current = stops.find((stop) => stop.id === stopId(progress));
  const path = current?.note.path;
  const gone = current && !files.some((file) => file.path === path);
  const active = away ? undefined : current;

  // Its identity is what sends the reader, so it changes with each jump.
  const spot = useMemo(() => {
    if (away) {
      return away.path ? away : undefined;
    }

    return gone || !path ? {} : { path, note: current?.id, jumps };
  }, [away, gone, path, current?.id, jumps]);

  function visit(stop?: Spot) {
    update(stop ?? { step: 0, note: 0 });
    setAway(undefined);
    setJumps(jumps + 1);
  }

  const follow = (from?: number): Follow => ({
    path: (wanted) => {
      const steps = stepsOn(tour.steps, wanted);
      const step = from && steps.includes(from) ? from : steps[0];

      if (step) {
        visit({
          step,
          note:
            tour.steps[step - 1]?.notes.findIndex(
              (note) => note.path === wanted,
            ) ?? 0,
        });
      } else {
        setAway({ path: wanted });
      }
    },
    step: (step) => visit({ step, note: 0 }),
  });

  const card = (stop: Stop, stale: boolean) => (
    <NoteCard
      stop={stop}
      active={stop === active}
      stale={stale}
      steps={tour.steps.length}
      follow={follow(stop.number)}
    />
  );

  const notes = new Map<string, DiffNote[]>();

  for (const stop of stops) {
    const own = notes.get(stop.note.path) ?? [];

    own.push({
      id: stop.id,
      locate: (hunks) => locate(hunks, stop.note),
      card: (lost) => card(stop, lost),
    });
    notes.set(stop.note.path, own);
  }

  const present = new Set(files.map((file) => file.path));

  const hiddenFrom = (shown: ReadonlySet<string>) =>
    new Set([...present].filter((entry) => !shown.has(entry)));

  return (
    <PartMount
      name="muxsy.changes/review"
      model={{
        session: review.session,
        pane: review.pane,
        agent: view.address,
        base: review.base,
        target: review.target,
        wide: view.wide,
        refresh,
        heading: (
          <>
            {picker}
            <span className={shell.count} role="status">
              {done.length} of {tour.steps.length} reviewed
            </span>
            <a
              className={sourceStyles.button}
              href={viewHref("muxsy.guide", view.target)}
            >
              Guide
            </a>
          </>
        ),
        guide: {
          label: "Steps and files",
          notes,
          tags,
          spot,
          onLeave: () => setAway({}),
          intro: (
            <div className={styles.overview}>
              {gone && current ? (
                <>
                  {card(current, false)}
                  <p className={shell.stale}>
                    {path} is no longer part of these changes.
                  </p>
                </>
              ) : (
                <Overview
                  review={review}
                  current={progress.step}
                  follow={follow()}
                />
              )}
            </div>
          ),
          steps: (shown) => {
            const hidden = hiddenFrom(shown);

            return (
              <Steps
                tour={tour}
                step={progress.step}
                done={done}
                hidden={hidden}
                onPick={(step) =>
                  visit({
                    step,
                    note: Math.max(
                      0,
                      tour.steps[step - 1]?.notes.findIndex(
                        (note) => !hidden.has(note.path),
                      ) ?? 0,
                    ),
                  })
                }
              />
            );
          },
          bar: (shown) => {
            const hidden = hiddenFrom(shown);

            return (
              <NoteBar
                tour={tour}
                route={stops.filter(
                  (stop) => stop === current || !hidden.has(stop.note.path),
                )}
                current={current}
                away={away !== undefined}
                done={done}
                onVisit={(stop) =>
                  visit(stop && { step: stop.number, note: stop.at })
                }
                onToggleDone={(step) =>
                  update({
                    done: done.includes(step)
                      ? done.filter((entry) => entry !== step)
                      : [...done, step],
                  })
                }
              />
            );
          },
        },
      }}
    />
  );
}

export function AnnotatedDiff(view: ViewProps) {
  return <Shell key={sessionKey(view.session)} view={view} Body={Body} />;
}
