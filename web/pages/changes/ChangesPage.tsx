import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type RefObject } from "react";
import { z } from "zod";
import type { Agent, Session } from "../../api/contracts.ts";
import { Method, sessionChangesSchema, type SessionChanges } from "../../api/contracts.ts";
import { href } from "../../app/route.ts";
import { LastReply } from "../../components/AgentPanel/LastReply.tsx";
import { Reply } from "../../components/AgentPanel/Reply.tsx";
import { AnnotationWorkspace } from "../../components/Annotations/AnnotationWorkspace.tsx";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { useLastReply } from "../../components/AgentPanel/useLastReply.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import { asking, displayName, hostOf, qualified, sessionKey } from "../../model/present.ts";
import { describeFile, emptyFilters, isViewed, matchingFiles, type FileChange, type Filters, type Viewed } from "./changeModel.ts";
import styles from "./ChangesPage.module.css";
import { Delta, FileSelector } from "./FileSelector.tsx";
import { Patch } from "./Patch.tsx";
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

function useChanges(session: Session, pane: string, contains: string, revision: number, enabled = true, path?: string): Load {
  const store = useDaemonStore();
  const { connection } = useDaemon();
  const online = connection.state === "live";
  const host = session.host;
  const id = session.short_id ?? session.id;
  const key = JSON.stringify([host, id, pane, contains, path]);
  const [read, setRead] = useState<{ key: string; revision: number; load: Load }>();
  useEffect(() => {
    if (!online || !enabled) {
      return;
    }
    let active = true;
    const timer = window.setTimeout(() => {
      void store.call(Method.changes, { host, session: id, pane, contains: contains || undefined, path }, sessionChangesSchema, 20_000).then(
        (data) => { if (active) { setRead({ key, revision, load: { kind: "ready", data } }); } },
        (error: Error) => { if (active) { setRead({ key, revision, load: { kind: "failed", problem: error.message } }); } },
      );
    }, contains ? 250 : 0);
    return () => { active = false; window.clearTimeout(timer); };
  }, [online, enabled, host, id, pane, contains, path, key, revision, store]);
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

type ReaderProps = { file?: FileChange; files: readonly FileChange[]; emptyNote: string; preview?: Load; wrap: boolean; split: boolean; viewed: Viewed; positions: Map<string, number>; onViewed: (file: FileChange) => void; onPick: (path: string) => void; checkout: Omit<Checkout, "path"> };

function PreviewPatch({ file, preview, split, wrap, positions, checkout }: { file: FileChange; preview?: Load; split: boolean; wrap: boolean; positions: Map<string, number>; checkout: Checkout }) {
  if (preview?.kind === "pending") {
    return <p className={styles.note} role="status">Loading this file’s diff…</p>;
  }
  if (preview?.kind === "failed") {
    return <p className={styles.problem} role="status">Could not load this file: {preview.problem}</p>;
  }
  return file.deferred ? <p className={styles.note}>This file no longer has changes. Refresh the list.</p> : <Patch key={`${file.path}:${file.fingerprint}`} file={file} split={split} wrap={wrap} positions={positions} checkout={checkout} />;
}

function Reader({ file, files, emptyNote, preview, wrap, split, viewed, positions, onViewed, onPick, checkout }: ReaderProps) {
  if (!file) {
    return <div className={styles.reader}><p className={styles.note}>{emptyNote}</p></div>;
  }
  const position = files.indexOf(file);
  const previous = files[position - 1];
  const next = files[position + 1];
  const read = preview?.kind === "ready" ? preview.data.files.find((entry) => entry.path === file.path) : undefined;
  const details = read ? describeFile(read) : file;
  const checked = isViewed(details, viewed);
  return <div className={styles.reader}>
    <header className={styles.fileHead}>
      <h2 className={styles.path}>{file.path}</h2>
      {details.deferred ? null : <Delta adds={details.adds} deletes={details.deletes} />}
      <button type="button" disabled={details.deferred || Boolean(details.problem)} aria-pressed={checked} onClick={() => onViewed(details)}>{checked ? "Viewed" : "Mark viewed"}</button>
    </header>
    <PreviewPatch file={details} preview={preview} split={split} wrap={wrap} positions={positions} checkout={{ ...checkout, path: file.path }} />
    <footer className={styles.navigation}>
      <button type="button" disabled={!previous} onClick={() => { if (previous) { onPick(previous.path); } }}>Previous file</button>
      <span role="status">{position + 1} of {files.length}</span>
      <button type="button" disabled={!next} onClick={() => { if (next) { onPick(next.path); } }}>Next file</button>
    </footer>
  </div>;
}

function useReviewFiles({ session, pane, base, revision }: Pick<ReviewProps, "session" | "pane" | "base" | "revision">, filters: Filters, viewed: Viewed, requested: string | undefined) {
  const contains = filters.contains.trim();
  const search = useChanges(session, pane, contains, revision, contains !== "");
  const total = useMemo(() => base.files.map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path)), [base.files]);
  const matching = search.kind === "ready" ? search.data.files : undefined;
  const found = useMemo(() => {
    if (!contains) {
      return total;
    }
    return (matching ?? []).map(describeFile).toSorted((left, right) => left.path.localeCompare(right.path));
  }, [contains, matching, total]);
  const files = matchingFiles(found, filters, viewed);
  const current = files.find((file) => file.path === requested) ?? files[0];
  const deferred = current?.deferred === true;
  const preview = useChanges(session, pane, "", revision, deferred, current?.path);
  const skipped = found.filter((file) => file.deferred).length;
  const emptyNote = noFileNote(contains, search, total.length);
  const searchProblem = search.kind === "failed" ? search.problem : undefined;
  const unsearched = search.kind === "ready" ? search.data.unsearched : 0;
  return { contains, search, total, files, current, deferred, preview, skipped, emptyNote, searchProblem, unsearched };
}

function Review({ session, pane, agent, base, revision, sourceHref }: ReviewProps) {
  const wide = useSyncExternalStore(subscribeWide, () => matchMedia(fullWidth).matches);
  const tools = useAnnotationTools();
  const jump = tools?.jump?.kind === "diff" ? tools.jump : undefined;
  const [savedFilters, setFilters] = useState<Filters>(emptyFilters);
  const filters = jump ? emptyFilters : savedFilters;
  const [requested, setRequested] = useState<string>();
  const viewedKey = `muxsy:changes:viewed:${session.host}:${base.root}`;
  const [viewed, setViewed] = useState(() => readViewed(viewedKey));
  const [listing, setFilesOpen] = useState(false);
  const filesOpen = !jump && listing;
  const [wrap, setWrap] = useState(true);
  const [split, setSplit] = useState(true);
  const [showSession, setShowSession] = useState(false);
  const filesButton = useRef<HTMLButtonElement>(null);
  const [positions] = useState(() => new Map<string, number>());
  const review = useReviewFiles({ session, pane, base, revision }, filters, viewed, jump?.path ?? requested);
  const { total, files, current, deferred, preview, emptyNote, searchProblem, unsearched } = review;
  const missing = jump && (jump.path !== current?.path || jump.root !== base.root);
  const alongside = wide && showSession ? agent : undefined;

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

  function pick(path: string) {
    tools?.clearJump();
    setRequested(path);
    if (filesOpen) {
      setFilesOpen(false);
      filesButton.current?.focus();
    }
  }

  return <div className={styles.review} data-files={filesOpen} data-alongside={Boolean(alongside)}>
    <ReviewToolbar review={review} missing={Boolean(missing)} filesButton={filesButton} filesOpen={filesOpen}
      onFiles={() => {
        if (jump) {
          setFilters(emptyFilters);
          setRequested(current?.path);
          tools?.clearJump();
        }
        setFilesOpen(!filesOpen);
      }}
      showAlongside={wide && Boolean(agent)} alongside={Boolean(alongside)} onAlongside={() => { setShowSession(!showSession); setFilesOpen(false); }}
      canSplit={wide && !alongside} split={split} onSplit={() => setSplit(!split)} wrap={wrap} onWrap={() => setWrap(!wrap)} />
    <div className={styles.workspace}>
      {alongside ? <ReplyAside agent={alongside} name={displayName(session.name)} /> : null}
      <FileSelector files={files} total={total} active={current?.path} filters={filters} viewed={viewed} onFilter={(next) => { tools?.clearJump(); setFilters(next); }} onPick={pick} searchProblem={searchProblem} unsearched={unsearched} />
      <Reader file={current} files={files} emptyNote={emptyNote} preview={deferred ? preview : undefined} wrap={wrap} split={wide && split && !alongside} viewed={viewed} positions={positions} onViewed={toggleViewed} onPick={pick} checkout={{ root: base.root, href: sourceHref }} />
    </div>
  </div>;
}

type ToolbarProps = {
  review: ReturnType<typeof useReviewFiles>; missing: boolean;
  filesButton: RefObject<HTMLButtonElement | null>; filesOpen: boolean; onFiles: () => void;
  showAlongside: boolean; alongside: boolean; onAlongside: () => void;
  canSplit: boolean; split: boolean; onSplit: () => void; wrap: boolean; onWrap: () => void;
};

function ReviewToolbar({ review, missing, filesButton, filesOpen, onFiles, showAlongside, alongside, onAlongside, canSplit, split, onSplit, wrap, onWrap }: ToolbarProps) {
  return <div className={styles.toolbar}>
    <ReviewStatus {...review} />
    {missing ? <span className={styles.problem} role="status">The original file is no longer in these changes. Its excerpt is in your draft.</span> : null}
    <button type="button" ref={filesButton} className={styles.filesButton} aria-controls="changes-files" aria-expanded={filesOpen} onClick={onFiles}>
      {filesOpen ? "Back to diff" : `Files (${review.files.length})`}
    </button>
    {showAlongside ? <button type="button" aria-pressed={alongside} onClick={onAlongside}>Session alongside</button> : null}
    {canSplit ? <button type="button" onClick={onSplit}>{split ? "Use unified" : "Use split"}</button> : null}
    <button type="button" aria-pressed={wrap} onClick={onWrap}>Wrap</button>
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

function Changes({ session, pane, fromAgent, agent, canSend }: { session: Session; pane: string; fromAgent?: string; agent?: Agent; canSend: boolean }) {
  const [revision, setRevision] = useState(0);
  const base = useChanges(session, pane, "", revision);
  const window = session.windows.find((item) => item.panes.some((candidate) => candidate.id === pane));
  const back = fromAgent ? href("inbox", fromAgent) : href("sessions", sessionKey(session), window?.id);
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
      <a className={styles.button} href={back}>Back to {fromAgent ? "Inbox" : "session"}</a>
      <button type="button" disabled={base.kind === "ready" && base.refreshing} onClick={() => setRevision(revision + 1)}>{base.kind === "ready" && base.refreshing ? "Refreshing…" : "Refresh"}</button>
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
  if (!list) {
    return <p role="status">Reading sessions…</p>;
  }
  const session = list.all.find((item) => !item.hidden && sessionKey(item) === selected);
  if (!session || !pane) {
    return <p className={styles.note}>The session or pane is unavailable. <a href={href("sessions")}>Back to Sessions</a></p>;
  }
  const agent = list.agents.find((item) => hostOf(item.host) === session.host && item.pane === pane);
  return <Changes key={`${selected}:${pane}`} session={session} pane={pane} fromAgent={fromAgent} agent={agent} canSend={hostCapabilities(list, session.host)?.agent_send !== false} />;
}
