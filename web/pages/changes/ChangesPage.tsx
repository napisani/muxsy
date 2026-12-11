import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type RefObject } from "react";
import { z } from "zod";
import type { Agent, Session } from "../../api/contracts.ts";
import { Method, sessionChangesSchema, type SessionChanges } from "../../api/contracts.ts";
import { href, routeOf } from "../../app/route.ts";
import { LastReply } from "../../components/AgentPanel/LastReply.tsx";
import { Reply } from "../../components/AgentPanel/Reply.tsx";
import { AnnotationWorkspace } from "../../components/Annotations/AnnotationWorkspace.tsx";
import { annotatedMessage, type DiffAnchor } from "../../components/Annotations/annotation.ts";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { useAnnotationDrafts, type Draft } from "../../components/Annotations/draftContext.ts";
import { useLastReply } from "../../components/AgentPanel/useLastReply.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { AgentState, asking, displayName, hostOf, qualified, sessionKey } from "../../model/present.ts";
import { describeFile, emptyFilters, isViewed, matchingFiles, type FileChange, type Filters, type Viewed } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { Delta, FileSelector } from "./FileSelector.tsx";
import { FilePicker } from "./FilePicker.tsx";
import { Patch, type EdgeJump } from "./Patch.tsx";
import { anchorDiff } from "./diffAnchor.ts";
import { hunkStops, sameComparison, type FileView } from "./diffRead.ts";
import type { Checkout } from "./diffAnchor.ts";

const fullWidth = "(min-width: 75rem)";
const viewedEntries = z.array(z.tuple([z.string(), z.string()]));

function readViewed(key: string): Viewed {
  try {
    return new Map(viewedEntries.parse(JSON.parse(localStorage.getItem(key) ?? "[]")));
  } catch {
    return new Map();
  }
}

function saveViewed(key: string, viewed: Viewed) {
  try {
    localStorage.setItem(key, JSON.stringify([...viewed]));
  } catch {
    // The current review can still track viewed files without storage.
  }
}

type Load = { kind: "pending" } | { kind: "ready"; data: SessionChanges; refreshing?: boolean } | { kind: "failed"; problem: string };

function subscribeWide(listener: () => void) {
  const media = matchMedia(fullWidth);
  media.addEventListener("change", listener);
  return () => media.removeEventListener("change", listener);
}

type ChangesSource = { session: Session; pane: string; revision: number };
type ChangesQuery = ChangesSource & { contains?: string; enabled?: boolean; path?: string; fullContext?: boolean };

function useChanges({ session, pane, contains = "", revision, enabled = true, path, fullContext = false }: ChangesQuery): Load {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const host = session.host;
  const id = session.short_id ?? session.id;
  const key = JSON.stringify([host, id, pane, contains, path, fullContext]);
  const [read, setRead] = useState<{ key: string; revision: number; load: Load }>();
  useEffect(() => {
    if (!online || !enabled) {
      return;
    }
    let active = true;
    const timer = window.setTimeout(() => {
      void store.call(Method.changes, { host, session: id, pane, contains: contains || undefined, path, full_context: fullContext || undefined }, sessionChangesSchema, 20_000).then(
        (data) => { if (active) { setRead({ key, revision, load: { kind: "ready", data } }); } },
        (error: Error) => { if (active) { setRead({ key, revision, load: { kind: "failed", problem: error.message } }); } },
      );
    }, contains ? 250 : 0);
    return () => { active = false; window.clearTimeout(timer); };
  }, [online, enabled, host, id, pane, contains, path, fullContext, key, revision, store]);
  if (read?.key !== key) {
    return { kind: "pending" };
  }
  if (read.revision === revision) {
    return read.load;
  }
  return read.load.kind === "ready" ? { ...read.load, refreshing: true } : { kind: "pending" };
}

function ReplyAside({ agent, name }: { agent: string; name: string }) {
  const reply = useLastReply(agent, true);
  return <aside className={styles.session} aria-label="Session alongside changes">
    <h2>{name}</h2>
    <LastReply address={agent} text={reply.state === "ready" ? reply.data : ""} empty={<p className={styles.note}>{reply.state === "loading" ? "Reading the last reply…" : "No last reply to show."}</p>} />
  </aside>;
}

type ReviewProps = { session: Session; pane: string; agent?: string; base: SessionChanges; revision: number; sourceHref: string };

type ReaderProps = ChangesSource & {
  file: FileChange; files: readonly FileChange[]; wrap: boolean; split: boolean; viewed: Viewed; positions: Map<string, number>;
  onViewed: (file: FileChange) => void; onPick: (path: string) => void; checkout: Omit<Checkout, "path">;
  onHunkBoundary: (path: string, direction: 1 | -1) => void; edge?: EdgeJump; embedded?: boolean; collapsed?: boolean;
  onCollapse?: () => void; active?: boolean;
};

function fileViewForJump(mode: FileView, file: FileChange, jump: NonNullable<ReturnType<typeof useAnnotationTools>>["jump"], root: string): FileView {
  if (jump?.kind !== "diff" || jump.root !== root || jump.path !== file.path || file.deferred) {
    return mode;
  }
  if (mode === "HEAD" || mode === "worktree") {
    return jump.side;
  }
  const inPreview = file.hunks.some(({ lines }, hunk) => anchorDiff({ href: jump.href, root: jump.root, path: file.path }, lines,
    { hunk, side: jump.side, number: jump.start }, { hunk, side: jump.side, number: jump.end },
  )?.excerpt === jump.excerpt);
  return inPreview ? mode : "context";
}

function contextNotice(requested: boolean, aligned: FileChange | undefined, complete: FileChange | undefined, context: Load): string | undefined {
  if (!requested || aligned) {
    return undefined;
  }
  switch (context.kind) {
    case "ready": return complete?.problem ?? "The file no longer matches this comparison. Refresh before opening more context.";
    case "failed": return context.problem;
    default: return "Reading more context…";
  }
}

function useFileContent({ file, session, pane, revision, checkout, onPick, active = true, collapsed = false }: ReaderProps) {
  const [mode, setMode] = useState<FileView>("diff");
  const tools = useAnnotationTools();
  const source = { session, pane, revision, path: file.path };
  const preview = useChanges({ ...source, enabled: file.deferred === true && active && !collapsed });
  const loaded = file.deferred && preview.kind === "ready" ? preview.data.files.find((entry) => entry.path === file.path) : undefined;
  const canonical = useMemo(() => loaded ? describeFile(loaded) : file, [file, loaded]);
  const requestedMode = fileViewForJump(mode, canonical, tools?.jump, checkout.root);
  const readFull = requestedMode !== "diff" && active && !collapsed && !canonical.deferred;
  const context = useChanges({ ...source, enabled: readFull, fullContext: true });
  const completeFile = context.kind === "ready" && context.data.full_context && context.data.root === checkout.root
    ? context.data.files.find((entry) => entry.path === file.path)
    : undefined;
  const complete = useMemo(() => completeFile ? describeFile(completeFile) : undefined, [completeFile]);
  const aligned = useMemo(() => complete && sameComparison(canonical, complete) ? complete : undefined, [canonical, complete]);
  const expandedPatch = readFull ? aligned : undefined;
  return {
    canonical, patch: expandedPatch ?? canonical, fileView: expandedPatch ? requestedMode : "diff" as const,
    requestedMode, setMode: (choice: FileView) => {
      if (tools?.jump?.kind === "diff") {
        onPick(file.path);
      }
      setMode(choice);
    },
    preview, problem: contextNotice(readFull, aligned, complete, context),
  };
}

const fileViews = z.enum(["HEAD", "worktree", "diff", "context"]);

function FileHead({ canonical, requestedMode, setMode, problem, viewed, onViewed, onCollapse, collapsed }: ReturnType<typeof useFileContent> &
  Pick<ReaderProps, "viewed" | "onViewed" | "onCollapse" | "collapsed">) {
  const checked = isViewed(canonical, viewed);
  const before = canonical.status !== "added" && canonical.status !== "untracked";
  const after = canonical.status !== "deleted";
  return <header className={styles.fileHead}>
    {onCollapse ? <button type="button" aria-expanded={!collapsed} onClick={onCollapse}>{collapsed ? "Expand" : "Collapse"} {canonical.path.split("/").at(-1)}</button> : null}
    <h2 className={styles.path}>{canonical.previous_path ? <span className={styles.previousPath}>{canonical.previous_path} → </span> : null}{canonical.path}</h2>
    {!canonical.deferred && !canonical.problem && !canonical.patch.includes("Binary files ") ? <label className={styles.fileView}><span>File view</span>
      <select value={requestedMode} onChange={(event) => {
        const choice = fileViews.safeParse(event.target.value);
        if (choice.success) {
          setMode(choice.data);
        }
      }}>
        <option value="diff">Diff</option>
        <option value="context">Diff with more context</option>
        {after ? <option value="worktree">Full worktree file</option> : null}
        {before ? <option value="HEAD">Full HEAD file</option> : null}
      </select>
    </label> : null}
    {canonical.deferred ? null : <Delta adds={canonical.adds} deletes={canonical.deletes} />}
    <button type="button" disabled={canonical.deferred || Boolean(canonical.problem)} aria-pressed={checked} onClick={() => onViewed(canonical)}>{checked ? "Viewed" : "Mark viewed"}</button>
    {problem ? <p className={styles.note} role="status">{problem}</p> : null}
  </header>;
}

function nextUnviewed(files: readonly FileChange[], current: number, viewed: Viewed): FileChange | undefined {
  return [...files.slice(current + 1), ...files.slice(0, Math.max(0, current))].find((entry) => !isViewed(entry, viewed));
}

function FileNavigation({ files, path, onPick, viewed }: Pick<ReaderProps, "files" | "onPick" | "viewed"> & { path: string }) {
  const position = files.findIndex((file) => file.path === path);
  const previous = files[position - 1];
  const next = files[position + 1];
  const unviewed = nextUnviewed(files, position, viewed);
  return <footer className={styles.navigation}>
    <button type="button" disabled={!previous} onClick={() => { if (previous) { onPick(previous.path); } }}>Previous file</button>
    <span role="status">{position + 1} of {files.length}</span>
    <button type="button" disabled={!unviewed} onClick={() => { if (unviewed) { onPick(unviewed.path); } }}>Next unviewed</button>
    <button type="button" disabled={!next} onClick={() => { if (next) { onPick(next.path); } }}>Next file</button>
  </footer>;
}

function FileBody({ props, data }: { props: ReaderProps; data: ReturnType<typeof useFileContent> }) {
  const { file, files, wrap, split, positions, onPick, checkout, edge, embedded = false, onHunkBoundary, active = true } = props;
  const { canonical, patch, fileView, preview } = data;
  if (!active) {
    return <p className={styles.streamPlaceholder}>Diff loads when you scroll here.</p>;
  }
  if (canonical.deferred) {
    let status = "Loading this file’s diff…";
    if (preview.kind === "failed") {
      status = `Could not load this file: ${preview.problem}`;
    } else if (preview.kind === "ready") {
      status = "This file no longer has changes. Refresh the list.";
    }
    return <p className={styles.note} role="status">{status}</p>;
  }
  return <Patch key={canonical.fingerprint} file={patch} canonical={canonical}
    fileView={fileView} split={split} wrap={wrap} embedded={embedded} positions={positions} edge={edge}
    checkout={{ ...checkout, path: file.path }} onMoveFile={(direction) => {
      const next = files[files.findIndex((entry) => entry.path === file.path) + direction];
      if (next) {
        onPick(next.path);
      }
    }} onHunkBoundary={(direction) => onHunkBoundary(file.path, direction)} />;
}

function Reader(props: ReaderProps) {
  const { file, files, viewed, onViewed, onPick, embedded, collapsed, onCollapse } = props;
  const data = useFileContent(props);
  return <div className={embedded ? styles.streamReader : styles.reader}>
    <FileHead {...data} viewed={viewed} onViewed={onViewed} onCollapse={onCollapse} collapsed={collapsed} />
    {collapsed ? null : <FileBody props={props} data={data} />}
    {embedded ? null : <FileNavigation files={files} onPick={onPick} viewed={viewed} path={file.path} />}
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

function useReviewFiles({ session, pane, base, revision }: Pick<ReviewProps, "session" | "pane" | "base" | "revision">, filters: Filters, viewed: Viewed, notes: ReadonlyMap<string, number>, requested: string | undefined) {
  const contains = filters.contains.trim();
  const search = useChanges({ session, pane, contains, revision, enabled: contains !== "" });
  const total = useMemo(() => base.files.map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path)), [base.files]);
  const matching = search.kind === "ready" ? search.data.files : undefined;
  const found = useMemo(() => {
    if (!contains) {
      return total;
    }
    return (matching ?? []).map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path));
  }, [contains, matching, total]);
  const files = matchingFiles(found, filters, viewed, notes);
  const current = files.find((file) => file.path === requested) ?? files[0];
  const skipped = found.filter((file) => file.deferred).length;
  const emptyNote = noFileNote(contains, search, total.length);
  const searchProblem = search.kind === "failed" ? search.problem : undefined;
  const unsearched = search.kind === "ready" ? search.data.unsearched : 0;
  return { contains, search, total, files, current, skipped, emptyNote, searchProblem, unsearched };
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

function useReviewState({ agent, base, tools, viewedKey }: {
  agent?: string; base: ReviewProps["base"]; tools: ReturnType<typeof useAnnotationTools>; viewedKey: string;
}) {
  const jump = tools?.jump?.kind === "diff" ? tools.jump : undefined;
  const [savedFilters, setFilters] = useState<Filters>(emptyFilters);
  const filters = jump ? emptyFilters : savedFilters;
  const [requested, setRequested] = useState<string>();
  const [viewed, setViewed] = useState(() => readViewed(viewedKey));
  const [listing, setFilesOpen] = useState(false);
  const filesOpen = !jump && listing;
  const [wrap, setWrap] = useState(true);
  const [split, setSplit] = useState(true);
  const [showSession, setShowSession] = useState(false);
  const [allFiles, setAllFiles] = useState(false);
  const [contrast, setContrast] = useState(false);
  const [picker, setPicker] = useState(false);
  const filesButton = useRef<HTMLButtonElement>(null);
  const [positions] = useState(() => new Map<string, number>());
  const { drafts } = useAnnotationDrafts();
  const notes = new Map<string, number>();
  for (const { anchor } of (agent ? drafts.get(agent)?.annotations ?? [] : [])) {
    if (anchor.kind === "diff" && anchor.root === base.root) {
      notes.set(anchor.path, (notes.get(anchor.path) ?? 0) + 1);
    }
  }
  function handlePick() {
    if (jump) {
      setFilters(emptyFilters);
    }
    tools?.clearJump();
    if (filesOpen) {
      setFilesOpen(false);
      filesButton.current?.focus();
    }
  }

  return { filters, setFilters, requested, setRequested, viewed, setViewed, filesOpen, setFilesOpen, wrap, setWrap, split, setSplit,
    setShowSession, showSession, allFiles, setAllFiles, contrast, setContrast, picker, setPicker, filesButton, positions, notes, jump, handlePick };
}

function Review({ session, pane, agent, base, revision, sourceHref }: ReviewProps) {
  const wide = useSyncExternalStore(subscribeWide, () => matchMedia(fullWidth).matches);
  const tools = useAnnotationTools();
  const viewedKey = `muxsy:changes:viewed:${session.host}:${base.root}`;
  const { filters, setFilters, requested, setRequested, viewed, setViewed, filesOpen, setFilesOpen, wrap, setWrap, split, setSplit,
    setShowSession, showSession, allFiles, setAllFiles, contrast, setContrast, picker, setPicker, filesButton, positions, notes, jump, handlePick } =
    useReviewState({ agent, base, tools, viewedKey });
  const review = useReviewFiles({ session, pane, base, revision }, filters, viewed, notes, jump?.path ?? requested);
  const { total, files, current, emptyNote, searchProblem, unsearched } = review;
  const missing = jump && (jump.path !== current?.path || jump.root !== base.root);
  const alongside = wide && showSession ? agent : undefined;
  const continuous = wide && allFiles && !alongside;
  const currentIndex = files.findIndex((file) => file === current);
  const currentPath = current?.path;
  const { closed, setClosed, edge, stream, pick, moveHunk, toggleFile } = useReviewNavigation({
    files, currentPath, continuous, jump, select: setRequested, onPick: handlePick,
  });

  function toggleFiles() {
    if (jump) {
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
    saveViewed(viewedKey, next);
  }

  function readerProps(file: FileChange): ReaderProps {
    return {
      session, pane, revision, file, files, wrap, split: wide && split && !alongside, viewed, positions,
      onViewed: toggleViewed, onPick: pick, onHunkBoundary: moveHunk, edge: edge?.path === file.path ? edge : undefined,
      checkout: { root: base.root, href: sourceHref },
    };
  }
  return <div className={styles.review} data-files={filesOpen} data-alongside={Boolean(alongside)} data-contrast={contrast}
    onKeyDown={(event) => {
      if (event.key === "p" && (event.metaKey || event.ctrlKey) && !event.altKey && !event.shiftKey && files.length) {
        event.preventDefault();
        setPicker(true);
      }
    }}>
    <ReviewToolbar review={review} missing={Boolean(missing)} filesButton={filesButton} filesOpen={filesOpen}
      onFiles={toggleFiles}
      showAlongside={wide && Boolean(agent)} alongside={Boolean(alongside)} onAlongside={() => { setShowSession(!showSession); setFilesOpen(false); }}
      canSplit={wide && !alongside} split={split} onSplit={() => setSplit(!split)} wrap={wrap} onWrap={() => setWrap(!wrap)}>
      <button type="button" aria-pressed={contrast} onClick={() => setContrast(!contrast)}>High contrast</button>
      <ReviewMode wide={wide && !alongside} continuous={continuous} files={files} currentIndex={currentIndex} viewed={viewed}
        onPicker={() => setPicker(true)} onContinuous={() => { setAllFiles(!allFiles); setFilesOpen(false); }} onCollapse={setClosed} onPick={pick} />
    </ReviewToolbar>
    <div className={styles.workspace}>
      {alongside ? <ReplyAside agent={alongside} name={displayName(session.name)} /> : null}
      <FileSelector files={files} total={total} active={current?.path} filters={filters} viewed={viewed} notes={notes} onFilter={(next) => { tools?.clearJump(); setFilters(next); }} onPick={pick} searchProblem={searchProblem} unsearched={unsearched} />
      <ReviewBody current={current} files={files} continuous={continuous} stream={stream} emptyNote={emptyNote} readerProps={readerProps} closed={closed} jump={jump} toggleFile={toggleFile} />
    </div>
    {picker ? <FilePicker files={files} pick={(path) => { pick(path); setPicker(false); }} close={() => setPicker(false)} /> : null}
  </div>;
}

function ReviewBody({ current, files, continuous, stream, emptyNote, readerProps, closed, jump, toggleFile }: {
  current?: FileChange; files: readonly FileChange[]; continuous: boolean; stream: React.RefObject<HTMLDivElement | null>;
  emptyNote: string; readerProps: (file: FileChange) => ReaderProps; closed: ReadonlySet<string>; jump?: DiffAnchor; toggleFile: (path: string) => void;
}) {
  if (!current) {
    return <div className={styles.reader}><p className={styles.note}>{emptyNote}</p></div>;
  }
  if (!continuous) {
    return <Reader key={current.path} {...readerProps(current)} />;
  }
  return <div className={styles.diffStream} data-diff-stream ref={stream} aria-label="Continuous diff">
    {files.map((file) => <StreamFile key={file.path} {...readerProps(file)} selected={current.path === file.path}
      collapsed={closed.has(file.path) && jump?.path !== file.path} onCollapse={() => toggleFile(file.path)} />)}
  </div>;
}

function ReviewMode({ wide, continuous, files, currentIndex, viewed, onPicker, onContinuous, onCollapse, onPick }: {
  wide: boolean; continuous: boolean; files: readonly FileChange[]; currentIndex: number; viewed: Viewed;
  onPicker: () => void; onContinuous: () => void; onCollapse: (paths: ReadonlySet<string>) => void; onPick: (path: string) => void;
}) {
  const unviewed = nextUnviewed(files, currentIndex, viewed);
  return <>
    <button type="button" disabled={!files.length} onClick={onPicker} title="Find file (Ctrl/⌘+P)">Find file…</button>
    {wide ? <button type="button" aria-pressed={continuous} onClick={onContinuous}>Continuous review</button> : null}
    {continuous ? <>
      <button type="button" onClick={() => onCollapse(new Set(files.map((file) => file.path)))}>Collapse all</button>
      <button type="button" onClick={() => onCollapse(new Set())}>Expand all</button>
      <button type="button" disabled={!unviewed} onClick={() => { if (unviewed) { onPick(unviewed.path); } }}>Next unviewed</button>
    </> : null}
  </>;
}

type ToolbarProps = {
  review: ReturnType<typeof useReviewFiles>; missing: boolean;
  filesButton: RefObject<HTMLButtonElement | null>; filesOpen: boolean; onFiles: () => void;
  showAlongside: boolean; alongside: boolean; onAlongside: () => void;
  canSplit: boolean; split: boolean; onSplit: () => void; wrap: boolean; onWrap: () => void; children: React.ReactNode;
};

function ReviewToolbar({ review, missing, filesButton, filesOpen, onFiles, showAlongside, alongside, onAlongside, canSplit, split, onSplit, wrap, onWrap, children }: ToolbarProps) {
  return <div className={styles.toolbar}>
    <ReviewStatus {...review} />
    {missing ? <span className={styles.problem} role="status">The original file is no longer in these changes. Its excerpt is in your draft.</span> : null}
    <button type="button" ref={filesButton} className={styles.filesButton} aria-controls="changes-files" aria-expanded={filesOpen} onClick={onFiles}>
      {filesOpen ? "Back to diff" : `Files (${review.files.length})`}
    </button>
    {showAlongside ? <button type="button" aria-pressed={alongside} onClick={onAlongside}>Session alongside</button> : null}
    {canSplit ? <button type="button" onClick={onSplit}>{split ? "Use unified" : "Use split"}</button> : null}
    <button type="button" aria-pressed={wrap} onClick={onWrap}>Wrap</button>
    {children}
  </div>;
}

function ReviewStatus({ total, skipped, contains, search, emptyNote }: { total: readonly FileChange[]; skipped: number; contains: string; search: Load; emptyNote: string }) {
  const partial = total.some((file) => file.deferred);
  return <>
    <span className={styles.totals}>{total.length} {total.length === 1 ? "file" : "files"} {partial ? null : <Delta adds={total.reduce((count, file) => count + file.adds, 0)} deletes={total.reduce((count, file) => count + file.deletes, 0)} />}</span>
    {contains && search.kind !== "ready" ? <span className={search.kind === "failed" ? styles.problem : styles.note} role="status">{emptyNote}</span> : null}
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
  return count ? "No files match the filters." : "No changes against HEAD.";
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

function Changes({ session, pane, fromAgent, agent, canSend, recovery }: {
  session: Session; pane: string; fromAgent?: string; agent?: Agent; canSend: boolean; recovery: readonly [string, Draft][];
}) {
  const [revision, setRevision] = useState(0);
  const base = useChanges({ session, pane, revision });
  const window = session.windows.find((item) => item.panes.some((candidate) => candidate.id === pane));
  const backToAgent = Boolean(fromAgent && agent);
  const back = backToAgent ? href("inbox", fromAgent) : href("sessions", sessionKey(session), window?.id);
  const sourceHref = href("changes", sessionKey(session), pane, fromAgent);
  const address = agent ? qualified(agent.host, agent.id) : undefined;
  const review = base.kind === "ready"
    ? <Review key={base.data.root} session={session} pane={pane} agent={address} base={base.data} revision={revision} sourceHref={sourceHref} />
    : null;
  const body = <>
    {review}
    {base.kind === "failed" ? <p className={styles.problem} role="status">Could not read changes: {base.problem}</p> : null}
    {base.kind === "pending" ? <p className={styles.note} role="status">Reading changes…</p> : null}
  </>;
  return <div className={styles.page}>
    <header className={styles.header}>
      <div className={styles.title}><h1>Changes</h1><span>{displayName(session.name)} · Worktree vs HEAD</span></div>
      <a className={styles.button} href={back}>Back to {backToAgent ? "Inbox" : "session"}</a>
      <button type="button" disabled={base.kind === "ready" && base.refreshing} onClick={() => setRevision(revision + 1)}>{base.kind === "ready" && base.refreshing ? "Refreshing…" : "Refresh"}</button>
      <RecoverDrafts entries={recovery} />
    </header>
    {agent && address && canSend
      ? <AnnotationWorkspace key={address} address={address} composer={<ChangesComposer agent={agent} address={address} />}>{body}</AnnotationWorkspace>
      : body}
  </div>;
}

function ChangesComposer({ agent, address }: { agent: Agent; address: string }) {
  return <div className={styles.composer}>
    {asking(agent)
      ? <p className={styles.waiting}>The agent is waiting. <a href={href("inbox", address)}>Open the agent</a> to answer before sending annotations.</p>
      : <Reply address={address} kind={agent.kind} waiting={false} />}
  </div>;
}

export default function ChangesPage({ selected, pane, fromAgent }: { selected?: string; pane?: string; fromAgent?: string }) {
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
      if (anchor.kind !== "diff") {
        return false;
      }
      const source = routeOf(anchor.href);
      return source.view === "changes" && source.selected === selected && source.window === pane;
    }));
  if (!list) {
    return <p role="status">Reading sessions…</p>;
  }
  if (!session || !pane) {
    return <div>
      <p className={styles.note}>The session or pane is unavailable. <a href={href("sessions")}>Back to Sessions</a></p>
      <RecoverDrafts entries={recovery} />
    </div>;
  }
  return <Changes key={`${selected}:${pane}`} session={session} pane={pane} fromAgent={fromAgent} agent={agent} canSend={canSend} recovery={recovery} />;
}
