import type { LineReview } from "../../api/contracts.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./ReviewMarks.module.css";

const states = ["open", "draft", "merged", "closed"] as const;

function stateOf(review: LineReview): (typeof states)[number] {
  return states.find((state) => state === review.state) ?? "open";
}

type CheckMark = {
  icon: "ciPassing" | "ciFailing" | "ciPending";
  label: string;
  tone: "passing" | "failing" | "pending";
};

function checkMark(checks: string | undefined): CheckMark | undefined {
  switch (checks) {
    case "passing":
      return { icon: "ciPassing", label: "checks passing", tone: "passing" };
    case "failing":
      return { icon: "ciFailing", label: "checks failing", tone: "failing" };
    case "pending":
      return { icon: "ciPending", label: "checks pending", tone: "pending" };
  }

  return undefined;
}

/** A review at a glance: its label in its state's color, one mark for its checks, and its verdict as a word only when that needs action. */
export function ReviewMarks({ review }: { review: LineReview }) {
  const state = stateOf(review);
  const check = checkMark(review.checks);

  return (
    <span className={styles.marks}>
      <span
        className={`${styles.number} ${styles[state]}`}
        title={review.title}
      >
        {review.label}
        {state === "open" ? null : (
          <span className="visually-hidden"> {state}</span>
        )}
      </span>
      {check && state !== "merged" && state !== "closed" ? (
        <span className={styles[check.tone]} title={check.label}>
          <Icon name={check.icon} size="sm" label={check.label} />
        </span>
      ) : null}
      {review.verdict === "changes-requested" ? (
        <span className={styles.changes} title="changes requested">
          changes<span className="visually-hidden"> requested</span>
        </span>
      ) : null}
      {review.verdict === "needed" ? (
        <span className={styles.review} title="review required">
          review<span className="visually-hidden"> required</span>
        </span>
      ) : null}
    </span>
  );
}
