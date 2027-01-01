import {
  Delta,
  HelpButton,
  sourceStyles as styles,
  type FileChange,
  type SessionChanges,
} from "@muxsy/sdk";
import { useId, type ReactNode } from "react";
import type { ReviewOptions } from "./Review.tsx";
import type { ReviewReading } from "./useReview.ts";

type ToolbarProps = {
  review: ReviewReading;
  options: ReviewOptions;
  versions: SessionChanges["review"];
  listId: string;
  /** Names the list of files. */
  label: string;
  guided: boolean;
  compact: boolean;
  /** Whether the ways to read fit beside the rest. */
  roomy: boolean;
  heading: ReactNode;
  refresh: ReactNode;
  onPicker: () => void;
};

export function ReviewToolbar({
  review,
  options,
  versions,
  listId,
  label,
  guided,
  compact,
  roomy,
  heading,
  refresh,
  onPicker,
}: ToolbarProps) {
  const id = useId();
  const { unviewed } = review;
  const { button, open, toggle } = review.list;
  const { wrap, setWrap, contrast, setContrast } = options;

  const find = (
    <button
      type="button"
      disabled={!review.files.length}
      onClick={onPicker}
      title="Find file (Ctrl/⌘+P)"
    >
      Find file…
    </button>
  );

  const modes = (
    <>
      <ReviewMode review={review} options={options} />
      {compact || review.continuous || guided ? (
        <button
          type="button"
          disabled={!unviewed}
          popoverTarget={roomy ? undefined : id}
          popoverTargetAction="hide"
          onClick={() => {
            if (unviewed) {
              review.pick(unviewed.path);
            }
          }}
        >
          Next unviewed
        </button>
      ) : null}
    </>
  );

  return (
    <header className={styles.toolbar}>
      {heading}
      <button
        type="button"
        ref={button}
        aria-controls={listId}
        onClick={toggle}
        aria-expanded={compact ? open : undefined}
        aria-pressed={compact ? undefined : open}
      >
        {compact && open ? "Back to diff" : label}
      </button>
      {compact ? null : find}
      {roomy ? modes : null}
      <button type="button" popoverTarget={id} aria-label="Review options">
        Options
      </button>
      <div id={id} popover="auto" className={styles.options}>
        <ReviewStatus {...review} />
        <div className={styles.optionsRow}>
          {compact ? find : null}
          {roomy ? null : modes}
          {refresh}
          <button
            type="button"
            aria-pressed={wrap}
            onClick={() => setWrap(!wrap)}
          >
            Wrap
          </button>
          <button
            type="button"
            aria-pressed={contrast}
            onClick={() => setContrast(!contrast)}
          >
            High contrast
          </button>
          <HelpButton />
        </div>
        <ReviewDetails review={versions} />
      </div>
      {review.missing ? (
        <span className={styles.problem} role="status">
          This annotation belongs to another comparison or a missing file. Its
          excerpt is in your draft.
        </span>
      ) : null}
    </header>
  );
}

function ReviewDetails({ review }: { review: SessionChanges["review"] }) {
  const { published, before, after } = review;

  if (!published) {
    return (
      <p>
        Live files against HEAD at open ({before.slice(0, 8)}). Refresh to use
        the latest commit.
      </p>
    );
  }

  return (
    <>
      <p>
        {published.repository}
        {published.label} · {published.head_repository}:{published.head_line} →{" "}
        {published.base_line}
      </p>
      <p>
        Merge base {before.slice(0, 8)} →{" "}
        {after ? `published head ${after.slice(0, 8)}` : "live worktree"}.
      </p>
      <p>
        {after
          ? "Excludes local commits and edits."
          : `Includes published head ${published.head.slice(0, 8)}, local commits and edits.`}{" "}
        Refresh to look the {published.noun} up again.
      </p>
    </>
  );
}

function ReviewStatus({
  total,
  skipped,
}: {
  total: readonly FileChange[];
  skipped: number;
}) {
  const partial = total.some((file) => file.deferred);

  return (
    <>
      <span className={styles.totals}>
        {total.length} {total.length === 1 ? "file" : "files"}{" "}
        {partial ? null : (
          <Delta
            adds={total.reduce((count, file) => count + file.adds, 0)}
            deletes={total.reduce((count, file) => count + file.deletes, 0)}
          />
        )}
      </span>
      {skipped > 0 ? (
        <span className={styles.note}>
          {skipped} diffs load on selection. Changed token and Hide viewed only
          check upfront previews.
        </span>
      ) : null}
    </>
  );
}

function ReviewMode({
  review,
  options,
}: Pick<ToolbarProps, "review" | "options">) {
  const { continuous, files, fold } = review;

  return (
    <>
      <button
        type="button"
        aria-pressed={options.split}
        onClick={() => options.setSplit(!options.split)}
      >
        Side by side
      </button>
      <button
        type="button"
        aria-pressed={continuous}
        onClick={review.toggleContinuous}
      >
        Continuous review
      </button>
      {continuous ? (
        <>
          <button
            type="button"
            onClick={() => fold(new Set(files.map((file) => file.path)))}
          >
            Collapse all
          </button>
          <button type="button" onClick={() => fold(new Set())}>
            Expand all
          </button>
        </>
      ) : null}
    </>
  );
}
