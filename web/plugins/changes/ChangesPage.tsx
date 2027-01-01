import {
  FeedbackButton,
  FeedbackDetails,
  TABLET,
  comparisonSchema,
  displayName,
  sourceHref,
  sourceStyles as styles,
  type Load,
  type Session,
  type SourceTarget,
  type ViewProps,
  useChanges,
  useMediaQuery,
} from "@muxsy/sdk";
import { Option, Schema } from "effect";
import { useState } from "react";
import { Review } from "./Review.tsx";

const parseComparison = Schema.decodeUnknownOption(comparisonSchema);

function ChangesHeading({
  back,
  backToAgent,
  session,
  target,
  base,
  filesHref,
}: {
  back: string;
  backToAgent: boolean;
  session: Session;
  target: SourceTarget;
  base: Load;
  filesHref?: string;
}) {
  const published =
    base.kind === "ready" ? base.data.review.published : undefined;

  const name = displayName(session.name);
  // Beside the list, the session's own header has its name and its other views.
  const compact = !useMediaQuery(TABLET);

  return (
    <>
      {compact ? (
        <>
          <a
            className={styles.button}
            href={back}
            aria-label={backToAgent ? "Back to Inbox" : "Back to session"}
          >
            Back
          </a>
          {filesHref ? (
            <a className={styles.button} href={filesHref}>
              Files
            </a>
          ) : null}
          <FeedbackButton compactOnly />
        </>
      ) : null}
      <div className={styles.title}>
        <h1 className={compact ? undefined : "visually-hidden"}>Changes</h1>
        <select
          aria-label="Comparison"
          value={target.comparison}
          onChange={(event) => {
            const mode = parseComparison(event.target.value);

            if (Option.isSome(mode)) {
              location.hash = sourceHref("changes", {
                ...target,
                comparison: mode.value,
              });
            }
          }}
        >
          <option value="worktree">Uncommitted</option>
          <option value="published">Published</option>
          <option value="everything">Everything</option>
        </select>
        <span title={name}>
          {[
            published
              ? `${published.label} → ${published.base_line}`
              : undefined,
            compact ? name : undefined,
          ]
            .filter(Boolean)
            .join(" · ")}
        </span>
      </div>
    </>
  );
}

export function Changes({
  session,
  target,
  address,
  back,
  route: { path },
  filesHref,
  wide,
}: ViewProps) {
  const backToAgent = Boolean(target.fromAgent && address);
  const { pane, comparison: mode } = target;
  const [revision, setRevision] = useState(0);
  const base = useChanges({ session, pane, revision, comparison: mode });

  const heading = (
    <ChangesHeading
      filesHref={filesHref}
      back={back}
      backToAgent={backToAgent}
      session={session}
      target={target}
      base={base}
    />
  );

  const refresh = (
    <button
      type="button"
      disabled={base.kind === "ready" && base.refreshing}
      onClick={() => setRevision(revision + 1)}
    >
      {base.kind === "ready" && base.refreshing ? "Refreshing…" : "Refresh"}
    </button>
  );

  const review =
    base.kind === "ready" ? (
      <Review
        path={path}
        heading={heading}
        refresh={refresh}
        key={base.data.review.key}
        session={session}
        pane={pane}
        agent={address}
        base={base.data}
        target={target}
        wide={wide}
      />
    ) : null;

  return (
    <>
      {review ? null : (
        <FeedbackDetails comparison={mode} loading={base.kind} />
      )}
      {review ?? (
        <header className={styles.header}>
          {heading}
          {refresh}
        </header>
      )}
      {base.kind === "failed" ? (
        <p className={styles.problem} role="status">
          Could not read changes: {base.problem}
        </p>
      ) : null}
      {base.kind === "pending" ? (
        <p className={styles.note} role="status">
          Reading changes…
        </p>
      ) : null}
    </>
  );
}
