import {
  FilePicker,
  FileSplit,
  TABLET,
  fuzzy,
  sessionKey,
  sourceStyles as styles,
  type FileChange,
  type ReviewGuide,
  type ReviewProps,
  useMediaQuery,
  useSessionSwitch,
  useSourcePanel,
} from "@muxsy/sdk";
import { useState, type ComponentProps } from "react";
import { FileSelector } from "./FileSelector.tsx";
import { Diffs } from "./Reader.tsx";
import { ReviewToolbar } from "./ReviewToolbar.tsx";
import { useReview, type ReviewReading } from "./useReview.ts";

export type ReviewOptions = ReturnType<typeof useReviewOptions>;

/** How each session has its diffs drawn. */
function useReviewOptions(session: string, roomy: boolean) {
  const [split, setSplit] = useSessionSwitch(session, "changes.split", roomy);
  const [wrap, setWrap] = useSessionSwitch(session, "changes.wrap", true);

  const [contrast, setContrast] = useSessionSwitch(
    session,
    "changes.contrast",
    false,
  );

  return { split, setSplit, wrap, setWrap, contrast, setContrast };
}

/** Reads the changed files of one comparison, one at a time or in one stream. */
export function Review({
  session,
  pane,
  agent,
  base,
  target,
  heading,
  refresh,
  path,
  wide,
  guide,
}: ReviewProps) {
  const compact = !useMediaQuery(TABLET);
  const roomy = wide && !compact;
  const options = useReviewOptions(sessionKey(session), roomy);
  const { split, wrap, contrast } = options;
  const [positions] = useState(() => new Map<string, number>());
  const [picker, setPicker] = useState(false);

  const review = useReview({
    session,
    pane,
    agent,
    base,
    path,
    guide,
    compact,
  });

  const { files, list } = review;

  const panel = useSourcePanel(
    files.length ? () => setPicker(true) : undefined,
    {
      files: list.open,
      continuous: review.continuous,
      wrap,
      diff: split ? "split" : "unified",
      contrast,
      visibleFiles: files.length,
      totalFiles: review.total.length,
      filePosition: review.position,
      filters: review.activeFilters,
      comparison: base.review.comparison,
      loading: "ready",
    },
  );

  return (
    <div
      {...panel.root}
      className={styles.review}
      data-files={list.open}
      data-contrast={contrast}
    >
      <ReviewToolbar
        review={review}
        options={options}
        versions={base.review}
        listId={panel.list.id}
        label={guide?.label ?? `Files (${files.length})`}
        guided={guide !== undefined}
        compact={compact}
        roomy={roomy}
        heading={heading}
        refresh={refresh}
        onPicker={() => setPicker(true)}
      />
      <div className={styles.workspace}>
        <FileSplit
          label={guide?.label ?? "Changed files"}
          list={panel.list}
          active={!compact && list.open}
          wide={wide}
          files={
            <ReviewFiles guide={guide} review={review} compact={compact} />
          }
        >
          <ReviewBody
            guide={guide}
            review={review}
            source={{ session, pane, base, target }}
            options={{ split, wrap, positions }}
          />
        </FileSplit>
      </div>
      {picker ? (
        <ChangedPicker
          files={files}
          pick={(path) => {
            review.pick(path);
            setPicker(false);
          }}
          close={() => setPicker(false)}
        />
      ) : null}
    </div>
  );
}

function ChangedPicker({
  files,
  pick,
  close,
}: {
  files: readonly FileChange[];
  pick: (path: string) => void;
  close: () => void;
}) {
  const [query, setQuery] = useState("");
  const filter = query.trim();

  const paths = files
    .filter((file) => !filter || fuzzy(file.path, filter))
    .map((file) => file.path);

  return (
    <FilePicker
      label="Changed file"
      query={query}
      change={setQuery}
      paths={paths}
      pick={pick}
      close={close}
    />
  );
}

const pathsOf = (files: readonly FileChange[]) =>
  new Set(files.map((file) => file.path));

const atIntro = ({ spot }: ReviewGuide) => spot !== undefined && !spot.path;

function ReviewFiles({
  guide,
  review,
  compact,
}: {
  guide?: ReviewGuide;
  review: ReviewReading;
  compact: boolean;
}) {
  const { files, continuous, reading } = review;
  const introduced = guide && !continuous && atIntro(guide);

  return (
    <>
      {guide?.steps(pathsOf(files))}
      <FileSelector
        compact={compact}
        files={files}
        total={review.total}
        active={introduced ? undefined : reading}
        filters={review.filters}
        viewed={review.viewed}
        notes={review.notes}
        tags={guide?.tags}
        onFilter={review.filter}
        onPick={review.pick}
        searchProblem={review.searchProblem}
        unsearched={review.unsearched}
      />
    </>
  );
}

function ReviewBody(props: ComponentProps<typeof Diffs>) {
  const { guide, review } = props;

  if (!guide) {
    return <Diffs {...props} />;
  }

  return (
    <div className={styles.reader}>
      <Diffs
        {...props}
        intro={review.continuous || atIntro(guide) ? guide.intro : undefined}
      />
      {guide.bar(pathsOf(review.files))}
    </div>
  );
}
