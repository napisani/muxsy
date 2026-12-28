import type { PullRequest } from "../../api/contracts.ts";
import { Icon } from "../Icon/Icon.tsx";
import styles from "./PrMarks.module.css";

function stateOf(pr: PullRequest): "open" | "draft" | "merged" | "closed" {
  const state = (pr.state ?? "").toLowerCase();

  if (state === "merged" || state === "closed") {
    return state;
  }

  return pr.draft ? "draft" : "open";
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

// PrMarks is a pull request at a glance: its number in its state's color, one
// mark for its checks, and its review only when the review needs action.
export function PrMarks({ pr }: { pr: PullRequest }) {
  const state = stateOf(pr);
  const check = checkMark(pr.checks);

  return (
    <span className={styles.marks}>
      <span className={`${styles.number} ${styles[state]}`} title={pr.title}>
        #{pr.number}
        {state === "open" ? null : (
          <span className="visually-hidden"> {state}</span>
        )}
      </span>
      {check && state !== "merged" && state !== "closed" ? (
        <span className={styles[check.tone]}>
          <Icon name={check.icon} size="sm" label={check.label} />
        </span>
      ) : null}
      {pr.stack_total && pr.stack_position ? (
        <span className={styles.stack} title="position in its stack">
          {pr.stack_position}/{pr.stack_total}
        </span>
      ) : null}
      {pr.review === "changes-requested" ? (
        <span className={styles.changes}>changes</span>
      ) : null}
      {pr.review === "required" ? (
        <span className={styles.review}>review</span>
      ) : null}
    </span>
  );
}
