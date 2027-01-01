import {
  Delta,
  PartMount,
  isViewed,
  sourceHref,
  sourceStyles as styles,
  type DiffReaderProps,
  type FileChange,
  type FileReading,
  type ReviewGuide,
  type ReviewProps,
  useAnnotationTools,
  useFileReading,
  useMediaQuery,
  useNear,
  useViewAvailable,
} from "@muxsy/sdk";
import {
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  type ReactNode,
} from "react";
import type { ReviewReading } from "./useReview.ts";

/** The comparison a file is read from. */
type Source = Pick<ReviewProps, "session" | "pane" | "base" | "target">;

type ReaderProps = {
  review: ReviewReading;
  source: Source;
  options: Pick<DiffReaderProps, "split" | "wrap" | "positions">;
  /** Set where a guide takes the place of the file navigation. */
  guide?: ReviewGuide;
  file: FileChange;
  /** One of several in the stream. */
  embedded?: boolean;
  active?: boolean;
};

function checkoutOf({ base, target }: Source) {
  const { key, before, after, published } = base.review;

  return {
    root: base.root,
    reviewKey: key,
    href: sourceHref("changes", target),
    range: { before, after, published },
  };
}

function ViewedButton({
  canonical,
  review,
}: {
  review: ReviewReading;
  canonical: FileChange;
}) {
  const checked = isViewed(canonical, review.viewed);

  return (
    <button
      type="button"
      title="Remember this version as reviewed in this browser"
      disabled={canonical.deferred || Boolean(canonical.problem)}
      aria-pressed={checked}
      onClick={() => review.toggleViewed(canonical)}
    >
      {checked ? "Viewed" : "Mark viewed"}
    </button>
  );
}

function FileHead({
  canonical,
  problem,
  onCollapse,
  collapsed,
  children,
}: FileReading & {
  children: ReactNode;
  collapsed?: boolean;
  onCollapse?: () => void;
}) {
  return (
    <header className={styles.fileHead}>
      {onCollapse ? (
        <button type="button" aria-expanded={!collapsed} onClick={onCollapse}>
          {collapsed ? "Expand" : "Collapse"} {canonical.path.split("/").at(-1)}
        </button>
      ) : null}
      <h2 className={styles.path}>
        {canonical.previous_path ? (
          <span className={styles.previousPath}>
            {canonical.previous_path} →{" "}
          </span>
        ) : null}
        {canonical.path}
      </h2>
      {canonical.deferred ? null : (
        <Delta adds={canonical.adds} deletes={canonical.deletes} />
      )}
      {children}
      {problem ? (
        <p className={styles.note} role="status">
          {problem}
        </p>
      ) : null}
    </header>
  );
}

function FileNavigation({
  review: { files, unviewed, pick },
  review,
  canonical,
}: {
  review: ReviewReading;
  canonical: FileChange;
}) {
  const position = files.findIndex((file) => file.path === canonical.path);
  const previous = files[position - 1];
  const next = files[position + 1];

  return (
    <footer
      className={styles.navigation}
      role="group"
      aria-label="File navigation"
    >
      <button
        type="button"
        aria-label="Previous file"
        disabled={!previous}
        onClick={() => {
          if (previous) {
            pick(previous.path);
          }
        }}
      >
        Previous
      </button>
      <span role="status">
        {position + 1} of {files.length}
      </span>
      <ViewedButton canonical={canonical} review={review} />
      <button
        type="button"
        className={styles.nextUnviewed}
        disabled={!unviewed}
        onClick={() => {
          if (unviewed) {
            pick(unviewed.path);
          }
        }}
      >
        Next unviewed
      </button>
      <button
        type="button"
        aria-label="Next file"
        disabled={!next}
        onClick={() => {
          if (next) {
            pick(next.path);
          }
        }}
      >
        Next
      </button>
    </footer>
  );
}

function FileBody({
  props,
  reading,
  showTools,
  annotating,
}: {
  props: ReaderProps;
  reading: FileReading;
  showTools: boolean;
  annotating: boolean;
}) {
  const {
    file,
    review,
    source,
    options,
    guide,
    embedded,
    active = true,
  } = props;

  const { files, pick, moveHunk } = review;
  const { jump, edge, spot } = review.placeIn(file);

  const { canonical, status } = reading;

  if (!active) {
    return (
      <p className={styles.streamPlaceholder}>
        Diff loads when you scroll here.
      </p>
    );
  }

  if (status) {
    return (
      <p className={styles.note} role="status">
        {status}
      </p>
    );
  }

  return (
    <PartMount
      key={canonical.fingerprint}
      name="muxsy.changes/reader"
      model={{
        ...options,
        jump,
        edge,
        spot,
        showTools,
        annotating,
        reading,
        embedded: embedded === true,
        notes: guide && (guide.notes.get(file.path) ?? []),
        checkout: {
          ...checkoutOf(source),
          path: file.path,
          previousPath: canonical.previous_path,
        },
        onMoveFile: (direction) => {
          const next =
            files[
              files.findIndex((entry) => entry.path === file.path) + direction
            ];

          if (next) {
            pick(next.path);
          }
        },
        onHunkBoundary: (direction) => moveHunk(file.path, direction),
      }}
    />
  );
}

function Reader(props: ReaderProps) {
  const { review, source, file, guide, embedded, active = true } = props;
  const place = review.placeIn(file);
  const collapsed = embedded && place.folded;

  const data = useFileReading({
    jump: place.jump,
    session: source.session,
    pane: source.pane,
    handle: source.base.review.handle,
    file,
    checkout: checkoutOf(source),
    visible: active && !collapsed,
  });

  const [showTools, setShowTools] = useState(Boolean(place.edge));
  const [selecting, setSelecting] = useState(false);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const tools = useAnnotationTools();
  const hasFiles = useViewAvailable("muxsy.files");
  const canRead = !collapsed && data.shown.hunks.length > 0;

  return (
    <div className={embedded ? styles.streamReader : styles.reader}>
      <FileHead
        {...data}
        onCollapse={embedded ? () => review.toggleFile(file.path) : undefined}
        collapsed={collapsed}
      >
        {hasFiles && file.status !== "deleted" ? (
          <a
            className={styles.button}
            href={sourceHref("files", source.target, file.path)}
          >
            Open in Files
          </a>
        ) : null}
        {canRead ? (
          <button
            type="button"
            aria-label="Find in file and navigate hunks"
            aria-expanded={showTools}
            onClick={() => setShowTools(!showTools)}
          >
            Find
          </button>
        ) : null}
        {canRead && touch && tools ? (
          <button
            type="button"
            disabled={!tools.enabled}
            aria-pressed={selecting}
            onClick={() => setSelecting(!selecting)}
          >
            Annotate
          </button>
        ) : null}
        {embedded || guide ? (
          <ViewedButton canonical={data.canonical} review={review} />
        ) : null}
      </FileHead>
      {collapsed ? null : (
        <FileBody
          props={props}
          reading={data}
          showTools={showTools}
          annotating={!touch || selecting}
        />
      )}
      {embedded || guide ? null : (
        <FileNavigation review={review} canonical={data.canonical} />
      )}
    </div>
  );
}

function StreamFile(props: ReaderProps) {
  const { file, review } = props;
  const ref = useRef<HTMLElement>(null);
  const near = useNear(ref);
  const [height, setHeight] = useState(0);
  const active = near || review.current?.path === file.path;
  const collapsed = review.placeIn(file).folded;

  // A patch that loads or folds moves what is at the top without a scroll.
  const resized = useEffectEvent((article: HTMLElement) => {
    if (article.parentElement) {
      review.stream.resized(article.parentElement);
    }
  });

  useEffect(() => {
    const article = ref.current;

    if (!active || collapsed || !article) {
      return;
    }

    const measure = new ResizeObserver(() => {
      setHeight(article.offsetHeight);
      resized(article);
    });

    measure.observe(article);

    return () => measure.disconnect();
  }, [active, collapsed]);

  return (
    <article
      data-file={file.path}
      ref={ref}
      className={styles.streamFile}
      aria-label={file.path}
      style={{ minHeight: active || collapsed ? undefined : height }}
    >
      <Reader {...props} embedded active={active} />
    </article>
  );
}

/** The diff of the file being read, or of every file in one stream. */
export function Diffs({
  intro,
  ...reader
}: Omit<ReaderProps, "file" | "embedded" | "active"> & {
  /** Shown ahead of the stream, or in place of the one file. */
  intro?: ReactNode;
}) {
  const { files, current, continuous, emptyNote } = reader.review;
  const { ref, scrolled } = reader.review.stream;

  if (intro && !(continuous && current)) {
    return <div className={styles.reader}>{intro}</div>;
  }

  if (!current) {
    return (
      <div className={styles.reader}>
        <p className={styles.note} role="status">
          {emptyNote}
        </p>
      </div>
    );
  }

  if (!continuous) {
    return <Reader key={current.path} {...reader} file={current} />;
  }

  return (
    <div
      className={styles.diffStream}
      data-diff-stream
      ref={ref}
      onScroll={(event) => scrolled(event.currentTarget)}
      aria-label="Continuous diff"
    >
      {intro}
      {files.map((file) => (
        <StreamFile key={file.path} {...reader} file={file} />
      ))}
    </div>
  );
}
