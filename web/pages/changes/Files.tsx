import { Activity, useMemo, useState } from "react";
import { Method, sessionFilesSchema, sessionSearchSchema, type Session } from "../../api/contracts.ts";
import { FeedbackButton, FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { sourceHref, type Route } from "../../app/route.ts";
import { displayName } from "../../model/present.ts";
import { useAnnotationTools } from "../../components/Annotations/annotationTools.ts";
import { useAnnotationDrafts } from "../../components/Annotations/draftContext.ts";
import { usePageKeys } from "../../hooks/usePageKeys.ts";
import { DESKTOP, TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { fileKinds, type FileKind } from "./changeModel.ts";
import { FilterGroup } from "./FileSelector.tsx";
import { Explorer } from "./Explorer.tsx";
import { FilePicker } from "./FilePicker.tsx";
import { fileKeys } from "./fileNavigation.ts";
import { FileSplit } from "./FileSplit.tsx";
import { alongsideAgent, type SessionAlongside } from "./alongside.ts";
import { AlongsideButton, ReplyAside } from "./ReplyAside.tsx";
import { SourceFile } from "./SourceFile.tsx";
import { useFiles, type Checkout } from "./useFiles.ts";
import styles from "./ChangesPage.module.css";

type PickFile = (path: string, line?: number) => void;

function KindFilters({ source, selected, change }: {
  source: Checkout; selected: readonly FileKind[]; change: (kinds: readonly FileKind[]) => void;
}) {
  const [requested, setRequested] = useState(false);
  const params = useMemo(() => requested ? { ...source, expected: source.checkout, count_kinds: true } : null, [source, requested]);
  const result = useFiles(Method.files, params, sessionFilesSchema, 0);
  const counts = result && "data" in result ? result.data.kind_counts : undefined;

  return <details className={styles.filters} onToggle={(event) => {
    if (event.currentTarget.open) {
      setRequested(true);
    }
  }}>
    <summary>Filters {selected.length !== fileKinds.length ? <small>(1 active)</small> : null}</summary>
    <div className={styles.filterBody}>
      <FilterGroup title="File kind" options={fileKinds} selected={selected} onChange={change}
        count={(kind) => counts?.[kind] ?? (result ? "—" : "…")} />
      {result && "problem" in result ? <p className={styles.problem} role="status">{result.problem}</p> : null}
      <button type="button" className={styles.resetFilters} onClick={() => change(fileKinds)}>Reset filters</button>
    </div>
  </details>;
}

function Search({ source, revision, pick }: { source: Checkout; revision: number; pick: PickFile }) {
  const [query, setQuery] = useState("");
  const [regex, setRegex] = useState(false);
  const [sensitive, setSensitive] = useState(false);
  const [include, setInclude] = useState("");
  const [exclude, setExclude] = useState("");

  const params = useMemo(() => query ? { ...source, query, regex, case_sensitive: sensitive, include, exclude } : null,
    [source, query, regex, sensitive, include, exclude]);

  const [stopped, setStopped] = useState<typeof params>(null);
  const result = useFiles(Method.search, params === stopped ? null : params, sessionSearchSchema, revision, 300);
  const data = result && "data" in result ? result.data : undefined;
  const groups = useMemo(() => Map.groupBy(data?.matches ?? [], (hit) => hit.path), [data]);

  return <>
    <label className={styles.search}>Search worktree<input type="search" value={query} placeholder="Find text in files"
      onChange={(event) => setQuery(event.target.value)} /></label>
    <div className={styles.selectorHead}>
      <button type="button" className={styles.filterOption} aria-pressed={sensitive} onClick={() => setSensitive(!sensitive)}>Match case</button>
      <button type="button" className={styles.filterOption} aria-pressed={regex} onClick={() => setRegex(!regex)}>Regex</button>
    </div>
    <label className={styles.search}>Include<input placeholder="src/**, *.go" value={include} onChange={(event) => setInclude(event.target.value)} /></label>
    <label className={styles.search}>Exclude<input placeholder="*_test.go" value={exclude} onChange={(event) => setExclude(event.target.value)} /></label>
    {params && !result ? <div className={styles.selectorHead}>
      <span role="status">{params === stopped ? "Search stopped." : "Searching…"}</span>
      <button type="button" className={styles.filterOption} onClick={() => setStopped(params === stopped ? null : params)}>{params === stopped ? "Retry" : "Stop"}</button>
    </div> : null}
    {result && "problem" in result ? <p role="status" className={styles.problem}>{result.problem}</p> : null}
    {data ? <p role="status" className={styles.note}>{data.matches.length} matching {data.matches.length === 1 ? "line" : "lines"} in {groups.size} {groups.size === 1 ? "file" : "files"}.
      {data.truncated ? " Results limited. Narrow your search." : ""}
      {data.skipped ? ` Skipped ${data.skipped} unreadable, binary or large files.` : ""}</p> : null}
    <div className={styles.treeBox} onKeyDown={fileKeys}>
      {[...groups].map(([path, hits]) => <details key={path} open className={styles.hits}>
        <summary title={path}>{path}</summary>
        {hits.map((hit) => <button type="button" className={styles.directory} title={hit.text} key={hit.line} onClick={() => pick(path, hit.line)}>
          <strong>{hit.line}</strong> {hit.text}
        </button>)}
      </details>)}
    </div>
  </>;
}

function useFileNotes(address?: string, checkout?: string) {
  const { drafts } = useAnnotationDrafts();
  const notes = new Map<string, number>();

  for (const { anchor } of address ? drafts.get(address)?.annotations ?? [] : []) {
    if (anchor.kind === "file" && anchor.checkout === checkout) {
      notes.set(anchor.path, (notes.get(anchor.path) ?? 0) + 1);
    }
  }

  return notes;
}

type Props = { session: Session; pane: string; route: Route; address?: string; back: string; alongside: SessionAlongside };

export function Files({ session, pane, route, address, back, alongside: shown }: Props) {
  const tools = useAnnotationTools();
  const [revision, setRevision] = useState(0);
  const [picker, setPicker] = useState(false);
  const [search, setSearch] = useState(false);
  const [kinds, setKinds] = useState<readonly FileKind[]>(fileKinds);
  const [browse, setBrowse] = useState<Route>();
  const compact = !useMediaQuery(TABLET);
  const wide = useMediaQuery(DESKTOP);
  const id = session.short_id ?? session.id;
  const host = session.host;
  const params = useMemo(() => ({ host, session: id, pane, directory: "" }), [host, id, pane]);
  const read = useFiles(Method.files, params, sessionFilesSchema, revision);
  const data = read && "data" in read ? read.data : undefined;
  const checkout = data?.checkout;
  const [positions] = useState(() => new Map<string, { page: number; top: number }>());
  const source = useMemo(() => checkout ? { host, session: id, pane, checkout } : undefined, [host, id, pane, checkout]);
  const filtered = useMemo(() => source && kinds.length !== fileKinds.length ? { ...source, kinds } : source, [source, kinds]);
  const path = route.path;
  const listing = !path || browse === route;
  const filesOpen = !compact || listing;
  const notes = useFileNotes(address, checkout);
  const alongside = alongsideAgent(shown, wide, address);

  usePageKeys((event) => {
    if (event.key === "p" && (event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey && data) {
      event.preventDefault();
      setPicker(true);
    }
  });

  function pick(file: string, line?: number) {
    tools?.clearJump();
    setBrowse(undefined);
    setPicker(false);
    location.hash = sourceHref("files", route, file, line);
  }

  return <div className={styles.review} data-files={filesOpen} data-alongside={Boolean(alongside)}>
    <FeedbackDetails files={filesOpen} alongside={Boolean(alongside)} search={search} filtering={kinds.length !== fileKinds.length} fileSelected={Boolean(path)} />
    <header className={styles.toolbar}>
      <a className={styles.button} href={back}>Back</a>
      <a className={styles.button} href={sourceHref("changes", route)}>Changes</a>
      <FeedbackButton compactOnly />
      <div className={`${styles.title} ${styles.live}`}><h1>Files</h1><span>Live worktree · {session.name}</span></div>
      {compact && path ? <button type="button" aria-expanded={listing} onClick={() => setBrowse(listing ? undefined : route)}>{listing ? "Back to file" : "Browse"}</button> : null}
      <AlongsideButton shown={shown} wide={wide} agent={address} />
      <button type="button" className={styles.quickOpen} disabled={!data} onClick={() => setPicker(true)}>Find file…</button>
      <button type="button" onClick={() => setRevision(revision + 1)}>Refresh</button>
    </header>
    {!read ? <p className={styles.note} role="status">Reading worktree…</p> : null}
    {read && "problem" in read ? <p className={styles.problem} role="status">{read.problem}</p> : null}
    {source && filtered && data ? <div key={checkout} className={styles.workspace}>
      <ReplyAside agent={alongside} name={displayName(session.name)} view="files" />
      <FileSplit label="Worktree files" controls="worktree-files" active={!compact} wide={wide} files={
        <aside className={styles.files} data-tree={!search} aria-label="Worktree files" id="worktree-files">
          <div className={styles.selectorHead}>
            <button type="button" className={styles.filterOption} aria-pressed={!search} onClick={() => setSearch(false)}>Files</button>
            <button type="button" className={styles.filterOption} aria-pressed={search} onClick={() => setSearch(true)}>Search</button>
          </div>
          <KindFilters source={source} selected={kinds} change={setKinds} />
          <div className={styles.explorer} hidden={search}><Explorer source={filtered} root={data} active={path} pick={pick} notes={notes} /></div>
          <Activity mode={search ? "visible" : "hidden"}>
            <div><Search source={filtered} revision={revision} pick={pick} /></div>
          </Activity>
        </aside>
      }>
        {path ? <SourceFile key={path} route={route} source={source} path={path} revision={revision} positions={positions} />
          : <div className={styles.reader}><p className={styles.note}>Select a file or search the live worktree.</p></div>}
      </FileSplit>
    </div> : null}
    {picker && filtered ? <FilePicker label="Worktree file" source={filtered} pick={pick} close={() => setPicker(false)} /> : null}
  </div>;
}
