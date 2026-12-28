import {
  Delta,
  FeedbackButton,
  FeedbackDetails,
  FilePicker,
  FileSplit,
  HelpButton,
  PartMount,
  TABLET,
  comparisonSchema,
  describeFile,
  displayName,
  emptyFilters,
  fuzzy,
  hunkStops,
  isViewed,
  matchingFiles,
  mountEffect,
  sourceHref,
  sourceStyles as styles,
  type DiffAnchor,
  type DiffCheckout as Checkout,
  type FileChange,
  type Filters,
  type Session,
  type SessionChanges,
  type SourceTarget,
  type ViewProps,
  type Viewed,
  useAnnotationTools,
  useMediaQuery,
  useNoteCounts,
  useRunEffect,
  useSourcePanel,
  useViewAvailable,
  useChanges,
  type ChangesSource,
  type Load,
  useFileReading,
  type FileReading,
  sessionKey,
  useSessionChoice,
  useSessionSwitch,
} from "@muxsy/sdk";
import {
  useEffect,
  useEffectEvent,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import { Effect, Option, Schema } from "effect";

import { FileSelector } from "./FileSelector.tsx";
import type { EdgeJump } from "./Patch.tsx";

const viewedEntries = Schema.fromJsonString(
  Schema.Array(Schema.Tuple([Schema.String, Schema.String])),
);

const parseComparison = Schema.decodeUnknownOption(comparisonSchema);

function readViewed(key: string) {
  return Effect.try(() => localStorage.getItem(key) ?? "[]").pipe(
    Effect.flatMap(Schema.decodeUnknownEffect(viewedEntries)),
    Effect.map((entries): Viewed => new Map(entries)),
    Effect.orElseSucceed((): Viewed => new Map()),
  );
}

function saveViewed(key: string, viewed: Viewed) {
  return Schema.encodeEffect(viewedEntries)([...viewed]).pipe(
    Effect.flatMap((data) => Effect.try(() => localStorage.setItem(key, data))),
    // The current review still tracks viewed files if browser storage is unavailable.
    Effect.ignore,
  );
}

type ReviewProps = ChangesSource & {
  path?: string;
  agent?: string;
  base: SessionChanges;
  target: SourceTarget;
  heading: ReactNode;
  refresh: ReactNode;
  wide: boolean;
};

type ReaderProps = ChangesSource & {
  jump?: DiffAnchor;
  handle: string;
  target: SourceTarget;
  file: FileChange;
  files: readonly FileChange[];
  unviewed?: FileChange;
  wrap: boolean;
  split: boolean;
  viewed: Viewed;
  positions: Map<string, number>;
  onViewed: (file: FileChange) => void;
  onPick: (path: string) => void;
  checkout: Omit<Checkout, "path">;
  onHunkBoundary: (path: string, direction: 1 | -1) => void;
  edge?: EdgeJump;
  embedded?: boolean;
  collapsed?: boolean;
  onCollapse?: () => void;
  active?: boolean;
};

function ViewedButton({
  canonical,
  viewed,
  onViewed,
}: Pick<ReaderProps, "viewed" | "onViewed"> & { canonical: FileChange }) {
  const checked = isViewed(canonical, viewed);

  return (
    <button
      type="button"
      title="Remember this version as reviewed in this browser"
      disabled={canonical.deferred || Boolean(canonical.problem)}
      aria-pressed={checked}
      onClick={() => onViewed(canonical)}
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
}: FileReading & { children: ReactNode } & Pick<
    ReaderProps,
    "onCollapse" | "collapsed"
  >) {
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

function nextUnviewed(
  files: readonly FileChange[],
  current: number,
  viewed: Viewed,
): FileChange | undefined {
  for (let step = 1; step < files.length; step++) {
    const file = files[(current + step) % files.length];

    if (file && !isViewed(file, viewed)) {
      return file;
    }
  }

  return undefined;
}

function FileNavigation({
  files,
  canonical,
  onPick,
  viewed,
  onViewed,
  unviewed,
}: Pick<
  ReaderProps,
  "files" | "onPick" | "viewed" | "onViewed" | "unviewed"
> & { canonical: FileChange }) {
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
            onPick(previous.path);
          }
        }}
      >
        Previous
      </button>
      <span role="status">
        {position + 1} of {files.length}
      </span>
      <ViewedButton canonical={canonical} viewed={viewed} onViewed={onViewed} />
      <button
        type="button"
        className={styles.nextUnviewed}
        disabled={!unviewed}
        onClick={() => {
          if (unviewed) {
            onPick(unviewed.path);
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
            onPick(next.path);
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
    files,
    wrap,
    split,
    positions,
    onPick,
    checkout,
    edge,
    embedded = false,
    onHunkBoundary,
    active = true,
  } = props;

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
        jump: props.jump,
        showTools,
        annotating,
        reading,
        split,
        wrap,
        embedded,
        positions,
        edge,
        checkout: {
          ...checkout,
          path: file.path,
          previousPath: canonical.previous_path,
        },
        onMoveFile: (direction) => {
          const next =
            files[
              files.findIndex((entry) => entry.path === file.path) + direction
            ];

          if (next) {
            onPick(next.path);
          }
        },
        onHunkBoundary: (direction) => onHunkBoundary(file.path, direction),
      }}
    />
  );
}

function Reader(props: ReaderProps) {
  const { files, viewed, onViewed, onPick, embedded, collapsed, onCollapse } =
    props;

  const { session, pane, handle, file, checkout, active = true } = props;

  const data = useFileReading({
    jump: props.jump,
    session,
    pane,
    handle,
    file,
    checkout,
    visible: active && !collapsed,
  });

  const [showTools, setShowTools] = useState(Boolean(props.edge));
  const [selecting, setSelecting] = useState(false);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const tools = useAnnotationTools();
  const hasFiles = useViewAvailable("muxsy.files");
  const canRead = !collapsed && data.shown.hunks.length > 0;

  return (
    <div className={embedded ? styles.streamReader : styles.reader}>
      <FileHead {...data} onCollapse={onCollapse} collapsed={collapsed}>
        {hasFiles && props.file.status !== "deleted" ? (
          <a
            className={styles.button}
            href={sourceHref("files", props.target, props.file.path)}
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
        {embedded ? (
          <ViewedButton
            canonical={data.canonical}
            viewed={viewed}
            onViewed={onViewed}
          />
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
      {embedded ? null : (
        <FileNavigation
          files={files}
          unviewed={props.unviewed}
          onPick={onPick}
          viewed={viewed}
          onViewed={onViewed}
          canonical={data.canonical}
        />
      )}
    </div>
  );
}

function StreamFile({
  selected,
  onResize,
  ...props
}: ReaderProps & {
  selected: boolean;
  onResize: (stream: HTMLElement) => void;
}) {
  const ref = useRef<HTMLElement>(null);
  const [near, setNear] = useState(false);
  const [height, setHeight] = useState(0);
  const active = near || selected;
  const { collapsed } = props;

  // A patch that loads or folds moves what is at the top without a scroll.
  const resized = useEffectEvent((article: HTMLElement) => {
    if (article.parentElement) {
      onResize(article.parentElement);
    }
  });

  useEffect(() => {
    const article = ref.current;

    if (!article) {
      return;
    }

    const observer = new IntersectionObserver(
      ([entry]) => setNear(Boolean(entry?.isIntersecting)),
      { rootMargin: "600px" },
    );

    observer.observe(article);

    return () => observer.disconnect();
  }, []);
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
      data-file={props.file.path}
      ref={ref}
      className={styles.streamFile}
      aria-label={props.file.path}
      style={{ minHeight: active || collapsed ? undefined : height }}
    >
      <Reader {...props} embedded active={active} />
    </article>
  );
}

function useReviewFiles(
  {
    session,
    pane,
    base,
    path,
  }: Pick<ReviewProps, "session" | "pane" | "base" | "path">,
  filters: Filters,
  viewed: Viewed,
  notes: ReadonlyMap<string, number>,
  requested: string | undefined,
) {
  const contains = filters.contains.trim();

  const search = useChanges({
    session,
    pane,
    contains,
    handle: base.review.handle,
    enabled: contains !== "",
  });

  const total = useMemo(
    () =>
      base.files
        .map(describeFile)
        .toSorted((left, right) => left.path.localeCompare(right.path)),
    [base.files],
  );

  const matching = search.kind === "ready" ? search.data.files : undefined;

  const found = useMemo(() => {
    if (!contains) {
      return total;
    }

    return (matching ?? [])
      .map(describeFile)
      .toSorted((left, right) => left.path.localeCompare(right.path));
  }, [contains, matching, total]);

  const files = matchingFiles(found, filters, viewed, notes);

  const unavailable =
    path && requested === path && !total.some((entry) => entry.path === path);

  const current = unavailable
    ? undefined
    : (files.find((file) => file.path === requested) ?? files[0]);

  const skipped = found.filter((file) => file.deferred).length;

  const emptyNote = unavailable
    ? `${path} has no changes in this comparison.`
    : noFileNote(contains, search, total.length);

  const searchProblem = search.kind === "failed" ? search.problem : undefined;
  const unsearched = search.kind === "ready" ? search.data.unsearched : 0;

  return {
    total,
    files,
    current,
    skipped,
    emptyNote,
    searchProblem,
    unsearched,
    versions: base.review,
  };
}

function fileAtTop(stream: HTMLElement, current?: string) {
  const line = stream.getBoundingClientRect().top + 1;

  const articles = [...stream.querySelectorAll<HTMLElement>("[data-file]")];

  const top = (article?: HTMLElement) =>
    article?.getBoundingClientRect().top ?? 0;

  // The last files can be too short to reach the top, so at the end one that
  // was picked and is still wholly in view keeps its place.
  if (stream.scrollTop + stream.clientHeight >= stream.scrollHeight - 1) {
    const kept = articles.find((article) => article.dataset.file === current);

    return kept && top(kept) >= line - 2
      ? current
      : articles.at(-1)?.dataset.file;
  }

  return (articles.findLast((article) => top(article) <= line) ?? articles[0])
    ?.dataset.file;
}

/** The file at the top of the continuous stream, until another is picked. */
function useReadingFile(
  files: readonly FileChange[],
  currentPath: string | undefined,
  continuous: boolean,
) {
  const [scrolled, setScrolled] = useState<{ from?: string; path?: string }>(
    {},
  );

  const followed =
    continuous &&
    scrolled.from === currentPath &&
    files.some((file) => file.path === scrolled.path);

  const reading = followed ? scrolled.path : currentPath;

  return {
    reading,
    follow: (stream: HTMLElement) => {
      const path = fileAtTop(stream, reading);

      setScrolled((last) =>
        last.from === currentPath && last.path === path
          ? last
          : { from: currentPath, path },
      );
    },
    unfollow: () => setScrolled({}),
  };
}

function useReviewNavigation({
  files,
  currentPath,
  continuous,
  jump,
  select,
  onPick,
}: {
  files: readonly FileChange[];
  currentPath?: string;
  continuous: boolean;
  jump?: DiffAnchor;
  select: (path: string) => void;
  onPick: () => void;
}) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const [edge, setEdge] = useState<EdgeJump & { path: string }>();
  const serial = useRef(0);
  const stream = useRef<HTMLDivElement>(null);
  const edgePath = edge?.path;
  const edgeSerial = edge?.serial;
  useLayoutEffect(() => {
    if (continuous && currentPath && edgePath !== currentPath && !jump) {
      stream.current
        ?.querySelector(`[data-file="${CSS.escape(currentPath)}"]`)
        ?.scrollIntoView({ block: "start" });
    }
  }, [continuous, currentPath, edgePath, edgeSerial, jump]);

  function toggleFile(path: string) {
    setClosed((previous) => {
      const next = new Set(previous);

      if (!next.delete(path)) {
        next.add(path);
      }

      return next;
    });
  }

  function pick(path: string) {
    onPick();
    select(path);
    setEdge(undefined);

    if (closed.has(path)) {
      toggleFile(path);
    }

    if (continuous && path === currentPath) {
      stream.current
        ?.querySelector(`[data-file="${CSS.escape(path)}"]`)
        ?.scrollIntoView({ block: "start" });
    }
  }

  function moveHunk(path: string, direction: 1 | -1) {
    let index = files.findIndex((file) => file.path === path) + direction;

    while (index >= 0 && index < files.length) {
      const file = files[index];

      if (file && (file.deferred || hunkStops(file.hunks).length)) {
        pick(file.path);
        setEdge({
          path: file.path,
          edge: direction === 1 ? "first" : "last",
          serial: ++serial.current,
        });

        return;
      }

      index += direction;
    }
  }

  return { closed, setClosed, edge, stream, pick, moveHunk, toggleFile };
}

function useReviewState({
  session,
  agent,
  base,
  compact,
  tools,
  viewedKey,
}: {
  session: string;
  agent?: string;
  compact: boolean;
  base: ReviewProps["base"];
  tools: ReturnType<typeof useAnnotationTools>;
  viewedKey: string;
}) {
  const target = tools?.jump?.kind === "diff" ? tools.jump : undefined;
  const jump = target?.reviewKey === base.review.key ? target : undefined;
  const otherComparison = target !== jump;
  const [savedFilters, setFilters] = useState<Filters>(emptyFilters);
  const filters = jump ? emptyFilters : savedFilters;
  const [requested, setRequested] = useSessionChoice(session, "changes.file");
  const [viewed, setViewed] = useState<Viewed>(() => new Map());

  useLayoutEffect(
    () => mountEffect(readViewed(viewedKey).pipe(Effect.map(setViewed))),
    [viewedKey],
  );

  const [sidebarOpen, setSidebarOpen] = useSessionSwitch(
    session,
    "changes.files",
    true,
  );

  const [compactListOpen, setCompactListOpen] = useState(false);
  const filesOpen = compact ? !jump && compactListOpen : sidebarOpen;
  const setFilesOpen = compact ? setCompactListOpen : setSidebarOpen;
  const [wrap, setWrap] = useSessionSwitch(session, "changes.wrap", true);

  const [continuous, setContinuous] = useSessionSwitch(
    session,
    "changes.continuous",
    false,
  );

  const [contrast, setContrast] = useSessionSwitch(
    session,
    "changes.contrast",
    false,
  );

  const [picker, setPicker] = useState(false);
  const filesButton = useRef<HTMLButtonElement>(null);
  const [positions] = useState(() => new Map<string, number>());
  const notes = useNoteCounts(agent, "diff", base.review.key);

  function handlePick() {
    if (jump) {
      setFilters(emptyFilters);
    }

    tools?.clearJump();

    setCompactListOpen(false);

    if (compact && filesOpen) {
      filesButton.current?.focus();
    }
  }

  return {
    filters,
    setFilters,
    requested,
    setRequested,
    viewed,
    setViewed,
    filesOpen,
    setFilesOpen,
    setCompactListOpen,
    wrap,
    setWrap,
    continuous,
    setContinuous,
    contrast,
    setContrast,
    picker,
    setPicker,
    filesButton,
    positions,
    notes,
    jump,
    otherComparison,
    handlePick,
  };
}

function activeFilters(filters: Filters) {
  const { kinds, changes, ...other } = filters;

  const active = {
    ...other,
    kinds: kinds.length !== emptyFilters.kinds.length,
    changes: changes.length !== emptyFilters.changes.length,
  };

  return Object.entries(active)
    .filter(([, value]) => Boolean(value))
    .map(([key]) => key)
    .join(", ");
}

function Review({
  session,
  pane,
  agent,
  base,
  target,
  heading,
  refresh,
  path,
  wide,
}: ReviewProps) {
  const compact = !useMediaQuery(TABLET);
  const roomy = wide && !compact;

  const [split, setSplit] = useSessionSwitch(
    sessionKey(session),
    "changes.split",
    roomy,
  );

  const tools = useAnnotationTools();
  const run = useRunEffect();
  const viewedKey = `muxsy:changes:viewed:${session.host}:${base.review.key}`;

  const {
    filters,
    setFilters,
    requested,
    setRequested,
    viewed,
    setViewed,
    filesOpen,
    setFilesOpen,
    setCompactListOpen,
    wrap,
    setWrap,
    continuous,
    setContinuous,
    contrast,
    setContrast,
    picker,
    setPicker,
    filesButton,
    positions,
    notes,
    jump,
    otherComparison,
    handlePick,
  } = useReviewState({
    session: sessionKey(session),
    agent,
    base,
    compact,
    tools,
    viewedKey,
  });

  useLayoutEffect(() => {
    if (path) {
      setRequested(path);
      setCompactListOpen(false);
      setFilters(emptyFilters);
    }
  }, [path, setFilters, setRequested, setCompactListOpen]);

  const review = useReviewFiles(
    { session, pane, base, path },
    filters,
    viewed,
    notes,
    jump?.path ?? requested,
  );

  const { total, files, current, emptyNote, searchProblem, unsearched } =
    review;

  const missing = otherComparison || (jump && jump.path !== current?.path);
  const currentPath = current?.path;

  const { reading, follow, unfollow } = useReadingFile(
    files,
    currentPath,
    continuous,
  );

  const readingIndex = files.findIndex((file) => file.path === reading);
  const unviewed = nextUnviewed(files, readingIndex, viewed);

  const { closed, setClosed, edge, stream, pick, moveHunk, toggleFile } =
    useReviewNavigation({
      files,
      currentPath,
      continuous,
      jump,
      select: setRequested,
      onPick: () => {
        unfollow();
        handlePick();
      },
    });

  const panel = useSourcePanel(
    files.length ? () => setPicker(true) : undefined,
    {
      files: filesOpen,
      continuous,
      wrap,
      diff: split ? "split" : "unified",
      contrast,
      visibleFiles: files.length,
      totalFiles: total.length,
      filePosition: readingIndex + 1,
      filters: activeFilters(filters),
      comparison: base.review.comparison,
      loading: "ready",
    },
  );

  function toggleFiles() {
    if (compact && jump) {
      setFilters(emptyFilters);
      setRequested(currentPath);
      tools?.clearJump();
    }

    setFilesOpen(!filesOpen);
  }

  function toggleViewed(file: FileChange) {
    const next = new Map(viewed);

    if (isViewed(file, viewed)) {
      next.delete(file.path);
    } else {
      next.set(file.path, file.fingerprint);
    }

    setViewed(next);
    run(saveViewed(viewedKey, next));
  }

  function readerProps(file: FileChange): ReaderProps {
    return {
      session,
      pane,
      target,
      jump: jump?.path === file.path ? jump : undefined,
      handle: base.review.handle,
      file,
      files,
      unviewed,
      wrap,
      split,
      viewed,
      positions,
      onViewed: toggleViewed,
      onPick: pick,
      onHunkBoundary: moveHunk,
      edge: edge?.path === file.path ? edge : undefined,
      checkout: {
        root: base.root,
        reviewKey: base.review.key,
        href: sourceHref("changes", target),
        range: {
          before: base.review.before,
          after: base.review.after,
          pull: base.review.pull,
        },
      },
    };
  }

  return (
    <div
      {...panel.root}
      className={styles.review}
      data-files={filesOpen}
      data-contrast={contrast}
    >
      <ReviewToolbar
        listId={panel.list.id}
        compact={compact}
        roomy={roomy}
        onPicker={() => setPicker(true)}
        showNext={compact || continuous}
        next={unviewed ? () => pick(unviewed.path) : undefined}
        heading={heading}
        refresh={refresh}
        review={review}
        missing={Boolean(missing)}
        filesButton={filesButton}
        filesOpen={filesOpen}
        onFiles={toggleFiles}
        contrast={contrast}
        onContrast={() => setContrast(!contrast)}
        wrap={wrap}
        onWrap={() => setWrap(!wrap)}
      >
        <ReviewMode
          split={split}
          onSplit={() => setSplit(!split)}
          continuous={continuous}
          files={files}
          onContinuous={() => {
            // One file at a time opens on the one being read.
            if (continuous && reading) {
              setRequested(reading);
            }

            setContinuous(!continuous);
          }}
          onCollapse={setClosed}
        />
      </ReviewToolbar>
      <div className={styles.workspace}>
        <FileSplit
          label="Changed files"
          list={panel.list}
          active={!compact && filesOpen}
          wide={wide}
          files={
            <FileSelector
              compact={compact}
              files={files}
              total={total}
              active={reading}
              filters={filters}
              viewed={viewed}
              notes={notes}
              onFilter={(next) => {
                tools?.clearJump();
                setFilters(next);
              }}
              onPick={pick}
              searchProblem={searchProblem}
              unsearched={unsearched}
            />
          }
        >
          <ReviewBody
            current={current}
            files={files}
            continuous={continuous}
            stream={stream}
            onScroll={follow}
            emptyNote={emptyNote}
            readerProps={readerProps}
            closed={closed}
            jump={jump}
            toggleFile={toggleFile}
          />
        </FileSplit>
      </div>
      {picker ? (
        <ChangedPicker
          files={files}
          pick={(path) => {
            pick(path);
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

function ReviewBody({
  current,
  files,
  continuous,
  stream,
  onScroll,
  emptyNote,
  readerProps,
  closed,
  jump,
  toggleFile,
}: {
  current?: FileChange;
  files: readonly FileChange[];
  continuous: boolean;
  stream: React.RefObject<HTMLDivElement | null>;
  onScroll: (stream: HTMLElement) => void;
  emptyNote: string;
  readerProps: (file: FileChange) => ReaderProps;
  closed: ReadonlySet<string>;
  jump?: DiffAnchor;
  toggleFile: (path: string) => void;
}) {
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
    return <Reader key={current.path} {...readerProps(current)} />;
  }

  return (
    <div
      className={styles.diffStream}
      data-diff-stream
      ref={stream}
      onScroll={(event) => onScroll(event.currentTarget)}
      aria-label="Continuous diff"
    >
      {files.map((file) => (
        <StreamFile
          key={file.path}
          {...readerProps(file)}
          selected={current.path === file.path}
          onResize={onScroll}
          collapsed={closed.has(file.path) && jump?.path !== file.path}
          onCollapse={() => toggleFile(file.path)}
        />
      ))}
    </div>
  );
}

function ReviewMode({
  split,
  onSplit,
  continuous,
  files,
  onContinuous,
  onCollapse,
}: {
  split: boolean;
  onSplit: () => void;
  continuous: boolean;
  files: readonly FileChange[];
  onContinuous: () => void;
  onCollapse: (paths: ReadonlySet<string>) => void;
}) {
  return (
    <>
      <button type="button" onClick={onSplit}>
        {split ? "Use unified" : "Use split"}
      </button>
      <button type="button" aria-pressed={continuous} onClick={onContinuous}>
        Continuous review
      </button>
      {continuous ? (
        <>
          <button
            type="button"
            onClick={() => onCollapse(new Set(files.map((file) => file.path)))}
          >
            Collapse all
          </button>
          <button type="button" onClick={() => onCollapse(new Set())}>
            Expand all
          </button>
        </>
      ) : null}
    </>
  );
}

type ToolbarProps = {
  listId: string;
  compact: boolean;
  next?: () => void;
  heading: ReactNode;
  refresh: ReactNode;
  contrast: boolean;
  onContrast: () => void;
  review: ReturnType<typeof useReviewFiles>;
  missing: boolean;
  filesButton: RefObject<HTMLButtonElement | null>;
  filesOpen: boolean;
  onFiles: () => void;
  roomy: boolean;
  onPicker: () => void;
  showNext: boolean;
  wrap: boolean;
  onWrap: () => void;
  children: React.ReactNode;
};

function ReviewToolbar({
  listId,
  compact,
  next,
  heading,
  refresh,
  contrast,
  onContrast,
  review,
  missing,
  filesButton,
  filesOpen,
  onFiles,
  roomy,
  onPicker,
  showNext,
  wrap,
  onWrap,
  children,
}: ToolbarProps) {
  const id = useId();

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
      {children}
      {showNext ? (
        <button
          type="button"
          disabled={!next}
          popoverTarget={roomy ? undefined : id}
          popoverTargetAction="hide"
          onClick={next}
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
        ref={filesButton}
        aria-controls={listId}
        onClick={onFiles}
        aria-expanded={compact ? filesOpen : undefined}
        aria-pressed={compact ? undefined : filesOpen}
      >
        {compact && filesOpen
          ? "Back to diff"
          : `Files (${review.files.length})`}
      </button>
      {compact ? null : find}
      {roomy ? modes : null}
      <button type="button" popoverTarget={id} aria-label="More review options">
        More
      </button>
      <div id={id} popover="auto" className={styles.options}>
        <ReviewStatus {...review} />
        <div className={styles.optionsRow}>
          {compact ? find : null}
          {roomy ? null : modes}
          {refresh}
          <button type="button" aria-pressed={wrap} onClick={onWrap}>
            Wrap
          </button>
          <button type="button" aria-pressed={contrast} onClick={onContrast}>
            High contrast
          </button>
          <HelpButton />
        </div>
        <ReviewDetails review={review.versions} />
      </div>
      {missing ? (
        <span className={styles.problem} role="status">
          This annotation belongs to another comparison or a missing file. Its
          excerpt is in your draft.
        </span>
      ) : null}
    </header>
  );
}

function ReviewDetails({ review }: { review: SessionChanges["review"] }) {
  const { pull, before, after } = review;

  if (!pull) {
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
        {pull.repository}#{pull.number} · {pull.head_repository}:
        {pull.head_line} → {pull.base_line}
      </p>
      <p>
        Merge base {before.slice(0, 8)} →{" "}
        {after ? `published head ${after.slice(0, 8)}` : "live worktree"}.
      </p>
      <p>
        {after
          ? "Excludes local commits and edits."
          : `Includes published head ${pull.head.slice(0, 8)}, local commits and edits.`}{" "}
        Refresh to resolve the PR again.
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

function noFileNote(contains: string, search: Load, count: number): string {
  if (contains && search.kind === "pending") {
    return "Searching changed files…";
  }

  if (contains && search.kind === "failed") {
    return `Content search failed: ${search.problem}`;
  }

  return count
    ? "No files match the filters."
    : "No changes in this comparison.";
}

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
  const pull = base.kind === "ready" ? base.data.review.pull : undefined;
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
          <option value="worktree">Worktree</option>
          <option value="published">Published PR</option>
          <option value="pr-local">PR + local</option>
        </select>
        <span title={name}>
          {[
            pull ? `#${pull.number} → ${pull.base_line}` : undefined,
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
