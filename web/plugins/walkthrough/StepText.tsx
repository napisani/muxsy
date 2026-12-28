import { Delta } from "@muxsy/sdk";
import { Diagrams, type Follow } from "./Diagram.tsx";
import type { Review } from "./NotedLines.tsx";
import styles from "./shell.module.css";
import { uncovered, type Step } from "./walkthrough.ts";

export function Check({ step }: { step: Step }) {
  return step.check ? (
    <p className={styles.check}>
      <b>Worth checking.</b> {step.check}
    </p>
  ) : null;
}

export function ReviewedButton({
  done,
  onToggle,
}: {
  done: boolean;
  onToggle: () => void;
}) {
  return (
    <button
      type="button"
      className={styles.button}
      aria-pressed={done}
      onClick={onToggle}
    >
      {done ? "Reviewed" : "Mark reviewed"}
    </button>
  );
}

export function Overview({
  review,
  current,
  follow,
}: {
  review: Review;
  current: number;
  follow: Follow;
}) {
  const { tour, files } = review;
  const missed = uncovered(tour, files).length;
  const partial = files.some((file) => file.deferred);

  return (
    <>
      <div className={styles.head}>
        <h1>{tour.title}</h1>
      </div>
      <p className={styles.prose}>{tour.summary}</p>
      <p className={styles.facts}>
        <span>
          {files.length} changed {files.length === 1 ? "file" : "files"}
        </span>
        {partial ? null : (
          <Delta
            adds={files.reduce((sum, file) => sum + file.adds, 0)}
            deletes={files.reduce((sum, file) => sum + file.deletes, 0)}
          />
        )}
        <span>
          {tour.steps.length}{" "}
          {tour.steps.length === 1 ? "step covers" : "steps cover"}{" "}
          {files.length - missed} of them
        </span>
      </p>
      {tour.overview ? (
        <Diagrams
          visuals={[tour.overview]}
          steps={tour.steps.length}
          current={current}
          follow={follow}
        />
      ) : null}
    </>
  );
}
