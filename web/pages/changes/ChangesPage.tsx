import { FeedbackButton, FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { HelpButton } from "../../app/HelpButton.tsx";
import { usePageKeys } from "../../hooks/usePageKeys.ts";
import { Activity, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Effect, Option, Schema } from "effect";
import type { Agent, Session } from "../../api/contracts.ts";
import { comparisonSchema, type Comparison, type SessionChanges } from "../../api/contracts.ts";
import { useChanges, type ChangesSource, type Load } from "./useChanges.ts";
import { useFileReading, type FileReading } from "./useFileReading.ts";
import { href, routeOf, sourceHref as linkTo, type Route } from "../../app/route.ts";
import { Files } from "./Files.tsx";
import { alongsideAgent, type SessionAlongside } from "./alongside.ts";
import { ReplyAside } from "./ReplyAside.tsx";
import { Reply } from "../../components/AgentPanel/Reply.tsx";
import { AnnotationWorkspace } from "../../components/Annotations/AnnotationWorkspace.tsx";
import { annotatedMessage, type DiffAnchor } from "../../components/Annotations/annotation.ts";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { useAnnotationDrafts, type Draft } from "../../components/Annotations/draftContext.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { DESKTOP, TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { AgentState, asking, displayName, hostOf, qualified, sessionKey } from "../../model/present.ts";
import { describeFile, emptyFilters, isViewed, matchingFiles, type FileChange, type Filters, type Viewed } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { Delta, FileSelector } from "./FileSelector.tsx";
import { FileSplit } from "./FileSplit.tsx";
import { FilePicker } from "./FilePicker.tsx";
import { Patch, type EdgeJump } from "./Patch.tsx";
import { hunkStops } from "./diffRead.ts";
import type { Checkout } from "./diffAnchor.ts";

const viewedEntries = Schema.fromJsonString(Schema.Array(Schema.Tuple([Schema.String, Schema.String])));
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

type ReviewProps = ChangesSource & { path?: string; agent?: string; base: SessionChanges; sourceHref: string; heading: ReactNode; refresh: ReactNode; alongside: SessionAlongside };

type ReaderProps = ChangesSource & {
  handle: string;
  file: FileChange; files: readonly FileChange[]; unviewed?: FileChange; wrap: boolean; split: boolean; viewed: Viewed; positions: Map<string, number>;
  onViewed: (file: FileChange) => void; onPick: (path: string) => void; checkout: Omit<Checkout, "path">;
  onHunkBoundary: (path: string, direction: 1 | -1) => void; edge?: EdgeJump; embedded?: boolean; collapsed?: boolean;
  onCollapse?: () => void; active?: boolean;
};

function ViewedButton({ canonical, viewed, onViewed }: Pick<ReaderProps, "viewed" | "onViewed"> & { canonical: FileChange }) {
  const checked = isViewed(canonical, viewed);

  return <button type="button" title="Remember this version as reviewed in this browser" disabled={canonical.deferred || Boolean(canonical.problem)} aria-pressed={checked} onClick={() => onViewed(canonical)}>{checked ? "Viewed" : "Mark viewed"}</button>;
}

function FileHead({ canonical, problem, onCollapse, collapsed, children }: FileReading & { children: ReactNode } &
  Pick<ReaderProps, "onCollapse" | "collapsed">) {
  return <header className={styles.fileHead}>
    {onCollapse ? <button type="button" aria-expanded={!collapsed} onClick={onCollapse}>{collapsed ? "Expand" : "Collapse"} {canonical.path.split("/").at(-1)}</button> : null}
    <h2 className={styles.path}>{canonical.previous_path ? <span className={styles.previousPath}>{canonical.previous_path} → </span> : null}{canonical.path}</h2>
    {canonical.deferred ? null : <Delta adds={canonical.adds} deletes={canonical.deletes} />}
    {children}
    {problem ? <p className={styles.note} role="status">{problem}</p> : null}
  </header>;
}

function nextUnviewed(files: readonly FileChange[], current: number, viewed: Viewed): FileChange | undefined {
  for (let step = 1; step < files.length; step++) {
    const file = files[(current + step) % files.length];

    if (file && !isViewed(file, viewed)) {
      return file;
    }
  }

  return undefined;
}

function FileNavigation({ files, canonical, onPick, viewed, onViewed, unviewed }: Pick<ReaderProps, "files" | "onPick" | "viewed" | "onViewed" | "unviewed"> & { canonical: FileChange }) {
  const position = files.findIndex((file) => file.path === canonical.path);
  const previous = files[position - 1];
  const next = files[position + 1];

  return <footer className={styles.navigation} role="group" aria-label="File navigation">
    <button type="button" aria-label="Previous file" disabled={!previous} onClick={() => { if (previous) { onPick(previous.path); } }}>Previous</button>
    <span role="status">{position + 1} of {files.length}</span>
    <ViewedButton canonical={canonical} viewed={viewed} onViewed={onViewed} />
    <button type="button" className={styles.nextUnviewed} disabled={!unviewed} onClick={() => { if (unviewed) { onPick(unviewed.path); } }}>Next unviewed</button>
    <button type="button" aria-label="Next file" disabled={!next} onClick={() => { if (next) { onPick(next.path); } }}>Next</button>
  </footer>;
}

function FileBody({ props, reading, showTools, annotating }: { props: ReaderProps; reading: FileReading; showTools: boolean; annotating: boolean }) {
  const { file, files, wrap, split, positions, onPick, checkout, edge, embedded = false, onHunkBoundary, active = true } = props;
  const { canonical, status } = reading;

  if (!active) {
    return <p className={styles.streamPlaceholder}>Diff loads when you scroll here.</p>;
  }

  if (status) {
    return <p className={styles.note} role="status">{status}</p>;
  }

  return <Patch showTools={showTools} annotating={annotating} key={canonical.fingerprint} reading={reading}
    split={split} wrap={wrap} embedded={embedded} positions={positions} edge={edge}
    checkout={{ ...checkout, path: file.path, previousPath: canonical.previous_path }} onMoveFile={(direction) => {
      const next = files[files.findIndex((entry) => entry.path === file.path) + direction];

      if (next) {
        onPick(next.path);
      }
    }} onHunkBoundary={(direction) => onHunkBoundary(file.path, direction)} />;
}

function Reader(props: ReaderProps) {
  const { files, viewed, onViewed, onPick, embedded, collapsed, onCollapse } = props;
  const { session, pane, handle, file, checkout, active = true } = props;
  const data = useFileReading({ session, pane, handle, file, checkout, visible: active && !collapsed });
  const [showTools, setShowTools] = useState(Boolean(props.edge));
  const [selecting, setSelecting] = useState(false);
  const touch = useMediaQuery("(pointer: coarse), (width < 50rem)");
  const tools = useAnnotationTools();
  const canRead = !collapsed && data.shown.hunks.length > 0;

  return <div className={embedded ? styles.streamReader : styles.reader}>
    <FileHead {...data} onCollapse={onCollapse} collapsed={collapsed}>
      {props.file.status !== "deleted" ? <a className={styles.button} href={linkTo("files", routeOf(props.checkout.href), props.file.path)}>Open in Files</a> : null}
      {canRead ? <button type="button" aria-label="Find in file and navigate hunks" aria-expanded={showTools} onClick={() => setShowTools(!showTools)}>Find</button> : null}
      {canRead && touch && tools ? <button type="button" disabled={!tools.enabled} aria-pressed={selecting}
        onClick={() => setSelecting(!selecting)}>Annotate</button> : null}
      {embedded ? <ViewedButton canonical={data.canonical} viewed={viewed} onViewed={onViewed} /> : null}
    </FileHead>
    {collapsed ? null : <FileBody props={props} reading={data} showTools={showTools} annotating={!touch || selecting} />}
    {embedded ? null : <FileNavigation files={files} unviewed={props.unviewed} onPick={onPick} viewed={viewed} onViewed={onViewed} canonical={data.canonical} />}
  </div>;
}

function StreamFile({ selected, ...props }: ReaderProps & { selected: boolean }) {
  const ref = useRef<HTMLElement>(null);
  const [near, setNear] = useState(false);
  const [height, setHeight] = useState(0);
  const active = near || selected;
  const { collapsed } = props;
  useEffect(() => {
    const article = ref.current;

    if (!article) {
      return;
    }

    const observer = new IntersectionObserver(([entry]) => setNear(Boolean(entry?.isIntersecting)), { rootMargin: "600px" });
    observer.observe(article);

    return () => observer.disconnect();
  }, []);
  useEffect(() => {
    const article = ref.current;

    if (!active || collapsed || !article) {
      return;
    }

    const measure = new ResizeObserver(() => setHeight(article.offsetHeight));
    measure.observe(article);

    return () => measure.disconnect();
  }, [active, collapsed]);

  return <article data-file={props.file.path} ref={ref} className={styles.streamFile} aria-label={props.file.path}
    style={{ minHeight: active || collapsed ? undefined : height }}>
    <Reader {...props} embedded active={active} />
  </article>;
}

function useReviewFiles({ session, pane, base, path }: Pick<ReviewProps, "session" | "pane" | "base" | "path">, filters: Filters, viewed: Viewed, notes: ReadonlyMap<string, number>, requested: string | undefined) {
  const contains = filters.contains.trim();
  const search = useChanges({ session, pane, contains, handle: base.review.handle, enabled: contains !== "" });
  const total = useMemo(() => base.files.map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path)), [base.files]);
  const matching = search.kind === "ready" ? search.data.files : undefined;

  const found = useMemo(() => {
    if (!contains) {
      return total;
    }

    return (matching ?? []).map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path));
  }, [contains, matching, total]);

  const files = matchingFiles(found, filters, viewed, notes);
  const unavailable = path && requested === path && !total.some((entry) => entry.path === path);
  const current = unavailable ? undefined : files.find((file) => file.path === requested) ?? files[0];
  const skipped = found.filter((file) => file.deferred).length;
  const emptyNote = unavailable ? `${path} has no changes in this comparison.` : noFileNote(contains, search, total.length);
  const searchProblem = search.kind === "failed" ? search.problem : undefined;
  const unsearched = search.kind === "ready" ? search.data.unsearched : 0;

  return { total, files, current, skipped, emptyNote, searchProblem, unsearched, versions: base.review };
}

function useReviewNavigation({ files, currentPath, continuous, jump, select, onPick }: {
  files: readonly FileChange[]; currentPath?: string; continuous: boolean; jump?: DiffAnchor;
  select: (path: string) => void; onPick: () => void;
}) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  const [edge, setEdge] = useState<(EdgeJump & { path: string })>();
  const serial = useRef(0);
  const stream = useRef<HTMLDivElement>(null);
  const edgePath = edge?.path;
  const edgeSerial = edge?.serial;
  useLayoutEffect(() => {
    if (continuous && currentPath && edgePath !== currentPath && !jump) {
      stream.current?.querySelector(`[data-file="${CSS.escape(currentPath)}"]`)?.scrollIntoView({ block: "start" });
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
      stream.current?.querySelector(`[data-file="${CSS.escape(path)}"]`)?.scrollIntoView({ block: "start" });
    }
  }

  function moveHunk(path: string, direction: 1 | -1) {
    let index = files.findIndex((file) => file.path === path) + direction;

    while (index >= 0 && index < files.length) {
      const file = files[index];

      if (file && (file.deferred || hunkStops(file.hunks).length)) {
        pick(file.path);
        setEdge({ path: file.path, edge: direction === 1 ? "first" : "last", serial: ++serial.current });

        return;
      }

      index += direction;
    }
  }

  return { closed, setClosed, edge, stream, pick, moveHunk, toggleFile };
}

function useReviewState({ agent, base, compact, tools, viewedKey }: {
  agent?: string; compact: boolean; base: ReviewProps["base"]; tools: ReturnType<typeof useAnnotationTools>; viewedKey: string;
}) {
  const target = tools?.jump?.kind === "diff" ? tools.jump : undefined;
  const jump = target?.reviewKey === base.review.key ? target : undefined;
  const otherComparison = target !== jump;
  const [savedFilters, setFilters] = useState<Filters>(emptyFilters);
  const filters = jump ? emptyFilters : savedFilters;
  const [requested, setRequested] = useState<string>();
  const [viewed, setViewed] = useState<Viewed>(() => new Map());

  useLayoutEffect(() => mountEffect(readViewed(viewedKey).pipe(Effect.map(setViewed))), [viewedKey]);
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [compactListOpen, setCompactListOpen] = useState(false);
  const filesOpen = compact ? !jump && compactListOpen : sidebarOpen;
  const setFilesOpen = compact ? setCompactListOpen : setSidebarOpen;
  const [wrap, setWrap] = useState(true);
  const [split, setSplit] = useState(true);
  const [allFiles, setAllFiles] = useState(false);
  const [contrast, setContrast] = useState(false);
  const [picker, setPicker] = useState(false);
  const filesButton = useRef<HTMLButtonElement>(null);
  const [positions] = useState(() => new Map<string, number>());
  const { drafts } = useAnnotationDrafts();
  const notes = new Map<string, number>();

  for (const { anchor } of (agent ? drafts.get(agent)?.annotations ?? [] : [])) {
    if (anchor.kind === "diff" && anchor.reviewKey === base.review.key) {
      notes.set(anchor.path, (notes.get(anchor.path) ?? 0) + 1);
    }
  }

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

  return { filters, setFilters, requested, setRequested, viewed, setViewed, filesOpen, setFilesOpen, setCompactListOpen, wrap, setWrap, split, setSplit,
    allFiles, setAllFiles, contrast, setContrast, picker, setPicker, filesButton, positions, notes, jump, otherComparison, handlePick };
}

function activeFilters(filters: Filters) {
  const { kinds, changes, ...other } = filters;

  const active = {
    ...other,
    kinds: kinds.length !== emptyFilters.kinds.length,
    changes: changes.length !== emptyFilters.changes.length,
  };

  return Object.entries(active).filter(([, value]) => Boolean(value)).map(([key]) => key).join(", ");
}

function Review({ session, pane, agent, base, sourceHref, heading, refresh, path, alongside: shown }: ReviewProps) {
  const wide = useMediaQuery(DESKTOP);
  const compact = !useMediaQuery(TABLET);
  const tools = useAnnotationTools();
  const run = useRunEffect();
  const viewedKey = `muxsy:changes:viewed:${session.host}:${base.review.key}`;

  const { filters, setFilters, requested, setRequested, viewed, setViewed, filesOpen, setFilesOpen, setCompactListOpen, wrap, setWrap, split, setSplit,
    allFiles, setAllFiles, contrast, setContrast, picker, setPicker, filesButton, positions, notes, jump, otherComparison, handlePick } =
    useReviewState({ agent, base, compact, tools, viewedKey });

  useLayoutEffect(() => {
    if (path) {
      setRequested(path);
      setCompactListOpen(false);
      setFilters(emptyFilters);
    }
  }, [path, setFilters, setRequested, setCompactListOpen]);

  const review = useReviewFiles({ session, pane, base, path }, filters, viewed, notes, jump?.path ?? requested);
  const { total, files, current, emptyNote, searchProblem, unsearched } = review;
  const missing = otherComparison || (jump && jump.path !== current?.path);
  const alongside = alongsideAgent(shown, wide, agent);
  const full = wide && !alongside;
  const continuous = full && allFiles;
  const currentIndex = files.findIndex((file) => file === current);
  const currentPath = current?.path;
  const unviewed = nextUnviewed(files, currentIndex, viewed);

  const { closed, setClosed, edge, stream, pick, moveHunk, toggleFile } = useReviewNavigation({
    files, currentPath, continuous, jump, select: setRequested, onPick: handlePick,
  });

  usePageKeys((event) => {
    if (event.key === "p" && (event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey && files.length) {
      event.preventDefault();
      setPicker(true);
    }
  });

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
      session, pane, handle: base.review.handle, file, files, unviewed, wrap, split: full && split, viewed, positions,
      onViewed: toggleViewed, onPick: pick, onHunkBoundary: moveHunk, edge: edge?.path === file.path ? edge : undefined,
      checkout: { root: base.root, reviewKey: base.review.key, href: sourceHref,
        range: { before: base.review.before, after: base.review.after, pull: base.review.pull } },
    };
  }

  return <div className={styles.review} data-files={filesOpen} data-alongside={Boolean(alongside)} data-contrast={contrast}>
    <FeedbackDetails files={filesOpen} alongside={Boolean(alongside)} continuous={continuous} wrap={wrap}
      diff={full && split ? "split" : "unified"} contrast={contrast} visibleFiles={files.length} totalFiles={total.length}
      filePosition={currentIndex + 1} filters={activeFilters(filters)} />
    <ReviewToolbar compact={compact} next={compact && unviewed ? () => pick(unviewed.path) : undefined} heading={heading} refresh={refresh} review={review} missing={Boolean(missing)} filesButton={filesButton} filesOpen={filesOpen}
      onFiles={toggleFiles} contrast={contrast} onContrast={() => setContrast(!contrast)}
      showAlongside={wide && Boolean(agent)} alongside={Boolean(alongside)} onAlongside={shown.toggle}
      canSplit={full} split={split} onSplit={() => setSplit(!split)} wrap={wrap} onWrap={() => setWrap(!wrap)}>
      <ReviewMode wide={full} continuous={continuous} files={files} unviewed={unviewed}
        onPicker={() => setPicker(true)} onContinuous={() => setAllFiles(!allFiles)} onCollapse={setClosed} onPick={pick} />
    </ReviewToolbar>
    <div className={styles.workspace}>
      <ReplyAside agent={alongside} name={displayName(session.name)} view="changes" />
      <FileSplit active={!compact && filesOpen} wide={full} files={
        <FileSelector compact={compact} files={files} total={total} active={current?.path} filters={filters} viewed={viewed} notes={notes} onFilter={(next) => { tools?.clearJump(); setFilters(next); }} onPick={pick} searchProblem={searchProblem} unsearched={unsearched} />
      }>
        <ReviewBody current={current} files={files} continuous={continuous} stream={stream} emptyNote={emptyNote} readerProps={readerProps} closed={closed} jump={jump} toggleFile={toggleFile} />
      </FileSplit>
    </div>
    {picker ? <FilePicker files={files} pick={(path) => { pick(path); setPicker(false); }} close={() => setPicker(false)} /> : null}
  </div>;
}

function ReviewBody({ current, files, continuous, stream, emptyNote, readerProps, closed, jump, toggleFile }: {
  current?: FileChange; files: readonly FileChange[]; continuous: boolean; stream: React.RefObject<HTMLDivElement | null>;
  emptyNote: string; readerProps: (file: FileChange) => ReaderProps; closed: ReadonlySet<string>; jump?: DiffAnchor; toggleFile: (path: string) => void;
}) {
  if (!current) {
    return <div className={styles.reader}><p className={styles.note} role="status">{emptyNote}</p></div>;
  }

  if (!continuous) {
    return <Reader key={current.path} {...readerProps(current)} />;
  }

  return <div className={styles.diffStream} data-diff-stream ref={stream} aria-label="Continuous diff">
    {files.map((file) => <StreamFile key={file.path} {...readerProps(file)} selected={current.path === file.path}
      collapsed={closed.has(file.path) && jump?.path !== file.path} onCollapse={() => toggleFile(file.path)} />)}
  </div>;
}

function ReviewMode({ wide, continuous, files, unviewed, onPicker, onContinuous, onCollapse, onPick }: {
  wide: boolean; continuous: boolean; files: readonly FileChange[]; unviewed?: FileChange;
  onPicker: () => void; onContinuous: () => void; onCollapse: (paths: ReadonlySet<string>) => void; onPick: (path: string) => void;
}) {
  return <>
    <button type="button" className={styles.quickOpen} disabled={!files.length} onClick={onPicker} title="Find file (Ctrl/⌘+P)">Find file…</button>
    {wide ? <button type="button" aria-pressed={continuous} onClick={onContinuous}>Continuous review</button> : null}
    {continuous ? <>
      <button type="button" onClick={() => onCollapse(new Set(files.map((file) => file.path)))}>Collapse all</button>
      <button type="button" onClick={() => onCollapse(new Set())}>Expand all</button>
      <button type="button" disabled={!unviewed} onClick={() => { if (unviewed) { onPick(unviewed.path); } }}>Next unviewed</button>
    </> : null}
  </>;
}

type ToolbarProps = {
  compact: boolean;
  next?: () => void;
  heading: ReactNode; refresh: ReactNode; contrast: boolean; onContrast: () => void;
  review: ReturnType<typeof useReviewFiles>; missing: boolean;
  filesButton: RefObject<HTMLButtonElement | null>; filesOpen: boolean; onFiles: () => void;
  showAlongside: boolean; alongside: boolean; onAlongside: () => void;
  canSplit: boolean; split: boolean; onSplit: () => void; wrap: boolean; onWrap: () => void; children: React.ReactNode;
};

function ReviewToolbar({ compact, next, heading, refresh, contrast, onContrast, review, missing, filesButton, filesOpen, onFiles, showAlongside, alongside, onAlongside, canSplit, split, onSplit, wrap, onWrap, children }: ToolbarProps) {
  const id = useId();

  return <header className={styles.toolbar}>
    {heading}
    <button type="button" ref={filesButton} aria-controls="changes-files" onClick={onFiles}
      aria-expanded={compact ? filesOpen : undefined} aria-pressed={compact ? undefined : filesOpen}>
      {compact && filesOpen ? "Back to diff" : `Files (${review.files.length})`}
    </button>
    {showAlongside ? <button type="button" aria-pressed={alongside} onClick={onAlongside}>Session alongside</button> : null}
    {canSplit ? <button type="button" onClick={onSplit}>{split ? "Use unified" : "Use split"}</button> : null}
    {children}
    <button type="button" popoverTarget={id} aria-label="More review options">More</button>
    <div id={id} popover="auto" className={styles.options}>
      <ReviewStatus {...review} />
      <div className={styles.optionsRow}>
        {refresh}
        {next ? <button type="button" popoverTarget={id} popoverTargetAction="hide" onClick={next}>Next unviewed</button> : null}
        <button type="button" aria-pressed={wrap} onClick={onWrap}>Wrap</button>
        <button type="button" aria-pressed={contrast} onClick={onContrast}>High contrast</button>
        <HelpButton />
      </div>
      <ReviewDetails review={review.versions} />
    </div>
    {missing ? <span className={styles.problem} role="status">This annotation belongs to another comparison or a missing file. Its excerpt is in your draft.</span> : null}
  </header>;
}

function ReviewDetails({ review }: { review: SessionChanges["review"] }) {
  const { pull, before, after } = review;

  if (!pull) {
    return <p>Live files against HEAD at open ({before.slice(0, 8)}). Refresh to use the latest commit.</p>;
  }

  return <>
    <p>{pull.repository}#{pull.number} · {pull.head_repository}:{pull.head_line} → {pull.base_line}</p>
    <p>Merge base {before.slice(0, 8)} → {after ? `published head ${after.slice(0, 8)}` : "live worktree"}.</p>
    <p>{after ? "Excludes local commits and edits." : `Includes published head ${pull.head.slice(0, 8)}, local commits and edits.`} Refresh to resolve the PR again.</p>
  </>;
}

function ReviewStatus({ total, skipped }: { total: readonly FileChange[]; skipped: number }) {
  const partial = total.some((file) => file.deferred);

  return <>
    <span className={styles.totals}>{total.length} {total.length === 1 ? "file" : "files"} {partial ? null : <Delta adds={total.reduce((count, file) => count + file.adds, 0)} deletes={total.reduce((count, file) => count + file.deletes, 0)} />}</span>
    {skipped > 0 ? <span className={styles.note}>{skipped} diffs load on selection. Changed token and Hide viewed only check upfront previews.</span> : null}
  </>;
}

function noFileNote(contains: string, search: Load, count: number): string {
  if (contains && search.kind === "pending") {
    return "Searching changed files…";
  }

  if (contains && search.kind === "failed") {
    return `Content search failed: ${search.problem}`;
  }

  return count ? "No files match the filters." : "No changes in this comparison.";
}

function RecoverDrafts({ entries }: { entries: readonly [string, Draft][] }) {
  return entries.map(([address, { delivery, text, annotations }]) => {
    let status = "This draft is not available to send here.";

    if (delivery.state === "pending") {
      status = delivery.note;
    } else if (delivery.state === "failed") {
      status = delivery.problem;
    }

    return <div key={address} className={styles.recovery}>
      <p role="status">{status}</p>
      <details>
        <summary>Recover draft for {address}</summary>
        <textarea aria-label={`Unsent message for ${address}`} rows={5} readOnly value={annotatedMessage(text, annotations)} />
      </details>
    </div>;
  });
}

function comparisonHref(session: Session, pane: string, fromAgent: string | undefined, mode: Comparison) {
  return linkTo("changes", { view: "changes", selected: sessionKey(session), window: pane, fromAgent, comparison: mode });
}

function ChangesHeading({ back, backToAgent, session, pane, fromAgent, mode, base, filesHref }: ChangesSource & {
  back: string; backToAgent: boolean; fromAgent?: string; mode: Comparison; base: Load; filesHref: string;
}) {
  const pull = base.kind === "ready" ? base.data.review.pull : undefined;
  const name = displayName(session.name);

  return <>
    <a className={styles.button} href={back} aria-label={backToAgent ? "Back to Inbox" : "Back to session"}>Back</a>
    <a className={styles.button} href={filesHref}>Files</a>
    <FeedbackButton compactOnly />
    <div className={styles.title}>
      <h1>Changes</h1>
      <select aria-label="Comparison" value={mode} onChange={(event) => {
        const mode = parseComparison(event.target.value);

        if (Option.isSome(mode)) {
          location.hash = comparisonHref(session, pane, fromAgent, mode.value);
        }
      }}>
        <option value="worktree">Worktree</option>
        <option value="published">Published PR</option>
        <option value="pr-local">PR + local</option>
      </select>
      <span title={name}>{pull ? `#${pull.number} → ${pull.base_line} · ` : ""}{name}</span>
    </div>
  </>;
}

function Changes({ session, pane, fromAgent, address, mode, back, backToAgent, path, filesHref, alongside }: ChangesSource & {
  fromAgent?: string; address?: string; mode: Comparison; back: string; backToAgent: boolean; path?: string; filesHref: string; alongside: SessionAlongside;
}) {
  const [revision, setRevision] = useState(0);
  const base = useChanges({ session, pane, revision, comparison: mode });
  const sourceHref = comparisonHref(session, pane, fromAgent, mode);
  const heading = <ChangesHeading filesHref={filesHref} back={back} backToAgent={backToAgent} session={session} pane={pane} fromAgent={fromAgent} mode={mode} base={base} />;
  const refresh = <button type="button" disabled={base.kind === "ready" && base.refreshing} onClick={() => setRevision(revision + 1)}>{base.kind === "ready" && base.refreshing ? "Refreshing…" : "Refresh"}</button>;

  const review = base.kind === "ready"
    ? <Review path={path} heading={heading} refresh={refresh} key={base.data.review.key} session={session} pane={pane} agent={address} base={base.data} sourceHref={sourceHref} alongside={alongside} />
    : null;

  return <>
    <FeedbackDetails comparison={mode} loading={base.kind} />
    {review ?? <header className={styles.header}>{heading}{refresh}</header>}
    {base.kind === "failed" ? <p className={styles.problem} role="status">Could not read changes: {base.problem}</p> : null}
    {base.kind === "pending" ? <p className={styles.note} role="status">Reading changes…</p> : null}
  </>;
}

function SourceViews({ route, session, pane, agent, canSend, recovery, mode }: ChangesSource & {
  route: Route; agent?: Agent; canSend: boolean; recovery: readonly [string, Draft][]; mode: Comparison;
}) {
  const { fromAgent, path } = route;
  const window = session.windows.find((item) => item.panes.some((candidate) => candidate.id === pane));
  const backToAgent = Boolean(fromAgent && agent);
  const back = backToAgent ? href("inbox", fromAgent) : href("sessions", sessionKey(session), window?.id);
  const address = agent ? qualified(agent.host, agent.id) : undefined;
  const files = route.view === "files";
  const [fileRoute, setFileRoute] = useState<Route>();
  const [showSession, setShowSession] = useState(false);
  const alongside: SessionAlongside = { on: showSession, toggle: () => setShowSession(!showSession) };

  if (files && fileRoute !== route) {
    setFileRoute(route);
  }

  const body = <>
    <Activity mode={files ? "hidden" : "visible"}>
      <Changes path={files ? undefined : path} session={session} pane={pane} fromAgent={fromAgent} mode={mode}
        filesHref={linkTo("files", route, fileRoute?.path, fileRoute?.line)} address={address} back={back} backToAgent={backToAgent} alongside={alongside} />
    </Activity>
    {fileRoute ? <Activity mode={files ? "visible" : "hidden"}>
      <Files session={session} pane={pane} route={fileRoute} address={address} back={back} alongside={alongside} />
    </Activity> : null}
  </>;

  return <div className={styles.page}>
    <FeedbackDetails host={session.host} session={session.id} pane={pane} agent={agent?.id} />
    <RecoverDrafts entries={recovery} />
    {agent && address && canSend
      ? <AnnotationWorkspace key={address} address={address} composer={<ChangesComposer agent={agent} address={address} />}>{body}</AnnotationWorkspace>
      : body}
  </div>;
}

function ChangesComposer({ agent, address }: { agent: Agent; address: string }) {
  return <div className={styles.composer}>
    {asking(agent)
      ? <p className={styles.waiting}><span>Answer before sending annotations.</span><a href={href("inbox", address)}>Answer agent</a></p>
      : <Reply address={address} agent={agent} waiting={false} />}
  </div>;
}

export default function ChangesPage({ route }: { route: Route }) {
  const { selected, window: pane, fromAgent, comparison } = route;
  const { list } = useDaemon();
  const { drafts } = useAnnotationDrafts();
  const session = list?.all.find((item) => !item.hidden && sessionKey(item) === selected);
  const livePane = session?.windows.some((window) => window.panes.some((item) => item.id === pane && !item.dead));

  const agent = livePane ? list?.agents.find((item) => (
    hostOf(item.host) === session?.host && item.pane === pane && item.state !== AgentState.exited &&
    (!fromAgent || qualified(item.host, item.id) === fromAgent)
  )) : undefined;

  const canSend = Boolean(list && session && agent && hostCapabilities(list, session.host)?.agent_send !== false);
  const recipient = canSend && agent ? qualified(agent.host, agent.id) : undefined;

  const recovery = [...drafts].filter(([address, draft]) => address !== recipient && (!fromAgent || fromAgent === address) &&
    draft.annotations.some(({ anchor }) => {
      if (anchor.kind === "text") {
        return false;
      }

      const source = routeOf(anchor.href);

      return source.selected === selected && source.window === pane;
    }));

  if (!list) {
    return <><FeedbackButton compactOnly /><p role="status">Reading sessions…</p></>;
  }

  if (!session || !pane) {
    return <div>
      <FeedbackButton compactOnly />
      <FeedbackDetails host={session?.host} session={session?.id} loading="unavailable" />
      <p className={styles.note}>The session or pane is unavailable. <a href={href("sessions")}>Back to Sessions</a></p>
      <RecoverDrafts entries={recovery} />
    </div>;
  }

  const mode = parseComparison(comparison ?? "worktree");

  if (Option.isNone(mode)) {
    return <div>
      <FeedbackButton compactOnly />
      <FeedbackDetails host={session.host} session={session.id} pane={pane} agent={agent?.id} comparison="unknown" />
      <p role="status">Unknown comparison. <a href={href("changes", selected, pane, fromAgent)}>Open Worktree</a></p>
    </div>;
  }

  return <SourceViews key={`${selected}:${pane}:${fromAgent ?? ""}`} route={route} mode={mode.value} session={session} pane={pane} agent={agent} canSend={canSend} recovery={recovery} />;
}
